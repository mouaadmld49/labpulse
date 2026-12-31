// Command agent is the LabPulse agent installed on each computer.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"labpulse/internal/agent"
	"labpulse/internal/agent/collector"
	"labpulse/internal/agent/service"
	"labpulse/internal/agent/transport"
	"labpulse/internal/agent/update"
	"labpulse/internal/protocol"
)

const usage = `Utilisation :
  labpulse-agent install -server ADRESSE -key CLÉ [-code S1-PC07]
  labpulse-agent version
  labpulse-agent status      montre le code de ce poste et ce que l'agent mesure
  labpulse-agent uninstall   supprime l'agent et ses données
  labpulse-agent run         utilisé par le service

Ajoute -quiet à install pour une installation sans question ni texte, par exemple
avec une stratégie de groupe. Relancée sur un poste déjà relié au serveur, elle ne
fait que mettre le programme à jour. Le résultat est écrit dans install.log.`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("commande manquante\n" + usage) //nolint:staticcheck // shown to a person.
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	server := flags.String("server", "", "adresse du serveur")
	key := flags.String("key", "", "clé d'installation")
	code := flags.String("code", "", "code du poste")
	quiet := flags.Bool("quiet", false, "sans texte")
	if err := flags.Parse(windowsStyle(args[1:])); err != nil {
		return err
	}
	switch args[0] {
	case "install":
		if *quiet {
			return service.Log("install.log", quietInstall(*server, *key, *code))
		}
		return install(*server, *key, *code)
	case "version":
		fmt.Println(agent.Version)
		return nil
	case "uninstall":
		if err := service.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Agent supprimé.")
		return nil
	case "status":
		return status()
	case "run":
		return work()
	default:
		return errors.New("commande inconnue\n" + usage) //nolint:staticcheck // shown to a person.
	}
}

// windowsStyle accepts /quiet as well as -quiet.
func windowsStyle(args []string) []string {
	if runtime.GOOS != "windows" {
		return args
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = a
		if name, ok := strings.CutPrefix(a, "/"); ok {
			out[i] = "-" + name
		}
	}
	return out
}

// quietInstall can run at every start of the computer: it does nothing when the
// agent is already there, in this version.
func quietInstall(server, key, code string) error {
	id, err := agent.LoadIdentity(service.StateDir)
	if err != nil && !errors.Is(err, agent.ErrNotInstalled) {
		return err
	}
	if err == nil && (server == "" || id.Server == server) {
		// Never back to an older version: the agent may have been updated since.
		if v := service.InstalledVersion(); v != "" && !protocol.Newer(agent.Version, v) {
			return nil
		}
		return service.Install()
	}
	if server == "" || key == "" {
		return errors.New("indique -server et -key")
	}
	if id, err = enroll(server, key, code); err != nil {
		return err
	}
	return service.Install()
}

func install(server, key, code string) error {
	id, err := enroll(server, key, code)
	if err != nil {
		return err
	}
	if err := service.Install(); err != nil {
		return err
	}
	fmt.Println("Agent installé et démarré.")
	printCode(id)
	if code != "" && id.Code == "" {
		fmt.Println("Attention : le code", code, "est déjà utilisé par un autre poste. Celui-ci est à placer.")
	}
	return nil
}

func enroll(server, key, code string) (agent.Identity, error) {
	if err := service.Prepare(); err != nil {
		return agent.Identity{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := agent.Enroll(ctx, server, key, code)
	if err != nil {
		return id, explain(err)
	}
	return id, id.Save(service.StateDir)
}

func status() error {
	id, err := agent.LoadIdentity(service.StateDir)
	if errors.Is(err, os.ErrPermission) {
		return errors.New("ouvre le terminal en tant qu'administrateur")
	}
	if err != nil {
		return err
	}
	printCode(id)
	fmt.Println("Serveur :", id.Server)
	r := collector.NewSystem()
	time.Sleep(time.Second)
	reading := r.Read(true)
	show := func(label string, v *float64, unit string) {
		if v == nil {
			fmt.Printf("%-12s non disponible\n", label)
			return
		}
		fmt.Printf("%-12s %.0f %s\n", label, *v, unit)
	}
	show("CPU", reading.CPU, "%")
	show("RAM", reading.RAM, "%")
	show("Température", reading.Temperature, "°C")
	for _, v := range r.Volumes() {
		fmt.Printf("Disque %-5s %.0f %% de %d Go\n", v.Name, 100*float64(v.UsedBytes)/float64(v.TotalBytes), v.TotalBytes/1e9)
	}
	for _, c := range r.Components() {
		model := c.Model
		if model == "" {
			model = "modèle non disponible"
		}
		fmt.Printf("%-12s %s\n", c.Kind, model)
	}
	return nil
}

func printCode(id agent.Identity) {
	if id.Code != "" {
		fmt.Println("Poste :", id.Code)
	}
	fmt.Println("Code court :", id.ShortCode)
}

func work() error {
	// The agent must stay light: one processor at a time, and little memory.
	runtime.GOMAXPROCS(1)
	debug.SetMemoryLimit(25 << 20)
	debug.SetGCPercent(50)
	id, err := agent.LoadIdentity(service.StateDir)
	if err != nil {
		return err
	}
	client, err := id.Client()
	if err != nil {
		return err
	}
	queue, err := agent.OpenQueue(service.StateDir)
	if err != nil {
		return err
	}
	log := service.Logger()
	log.Info("agent started", "version", agent.Version, "waiting_minutes", queue.Len())
	a := agent.New(client, collector.NewSystem(), queue, time.Now, log)
	updater := update.Updater{
		Source: client, Key: update.Key(), Current: agent.Version, System: runtime.GOOS,
		Program: service.ProgramPath(), State: filepath.Join(service.StateDir, "update.json"),
	}
	back, err := updater.Started()
	if err != nil {
		log.Error("cannot follow the last update", "error", err)
	}
	if back {
		log.Error("this version never reached the server: the former one is back", "version", agent.Version)
		// The service ends at once; the system starts it again.
		return service.Run(func(context.Context, <-chan agent.PowerEvent, func() string) {})
	}
	a.UpdateWith(updater, runtime.GOOS)
	return service.Run(a.Run)
}

func explain(err error) error {
	var s *transport.StatusError
	if errors.As(err, &s) {
		switch s.Code {
		case "invalid_token":
			return errors.New("cette clé est inconnue, expirée ou déjà entièrement utilisée")
		case "invalid_device_code":
			return errors.New("le code d'un poste ressemble à S1-PC07")
		}
	}
	return err
}
