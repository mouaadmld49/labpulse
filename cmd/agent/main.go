// Command agent is the LabPulse agent installed on each computer.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"labpulse/internal/agent"
	"labpulse/internal/agent/collector"
	"labpulse/internal/agent/service"
	"labpulse/internal/agent/transport"
)

const usage = `Utilisation :
  labpulse-agent install -server ADRESSE -key CLÉ [-code S1-PC07]
  labpulse-agent status      montre le code de ce poste et ce que l'agent mesure
  labpulse-agent uninstall   supprime l'agent et ses données
  labpulse-agent run         utilisé par le service`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("commande manquante\n" + usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	server := flags.String("server", "", "adresse du serveur")
	key := flags.String("key", "", "clé d'installation")
	code := flags.String("code", "", "code du poste")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "install":
		return install(*server, *key, *code)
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
		return errors.New("commande inconnue\n" + usage)
	}
}

func install(server, key, code string) error {
	if err := service.Prepare(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := agent.Enroll(ctx, server, key, code)
	if err != nil {
		return explain(err)
	}
	if err := id.Save(service.StateDir); err != nil {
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
	return service.Run(agent.New(client, collector.NewSystem(), queue, time.Now, log).Run)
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
