package main

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type computerSetup struct {
	*dialog
	kit    string
	agent  string
	start  runner
	now    func() time.Time
	reach  func(host string) error
	hasOne func() bool
}

func newComputerSetup(d *dialog, kit string) *computerSetup {
	agent := filepath.Join(kit, "agents", "windows", "labpulse-agent.exe")
	if runtime.GOOS == "linux" {
		agent = "/usr/local/sbin/labpulse-agent-setup" // copied by installer.sh
	}
	return &computerSetup{
		dialog: d, kit: kit, agent: agent,
		start: execute, now: time.Now, reach: reach,
		hasOne: func() bool { _, err := os.Stat(installedAgent()); return err == nil },
	}
}

func reach(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	c, err := (&net.Dialer{Timeout: 5 * time.Second}).Dial("tcp", net.JoinHostPort(u.Hostname(), port)) //nolint:gosec,noctx // typed by the installer; short.
	if err != nil {
		return errors.New("ce PC ne joint pas le serveur " + address + ". Vérifie le câble ou le Wi-Fi, et que le serveur est allumé")
	}
	return c.Close()
}

func (c *computerSetup) run() error {
	if err := missing(c.agent); err != nil {
		return err
	}
	if c.hasOne() {
		c.say("\nL'agent est déjà installé sur ce PC.")
		c.say("1. Voir son état\n2. Le réinstaller\n3. Le supprimer")
		choice, err := c.number("Ton choix", "1", 1, 3)
		if err != nil {
			return err
		}
		switch choice {
		case 1:
			return c.start(nil, c.out, c.agent, "status")
		case 3:
			if sure, err := c.yes("Supprimer l'agent et ses données de ce PC ?"); err != nil || !sure {
				return err
			}
			return c.start(nil, c.out, c.agent, "uninstall")
		}
	}
	c.total = 3

	c.title("le serveur")
	s := loadSettings(c.kit)
	if s.usable(c.now()) {
		c.say("Serveur : %s (réglages trouvés sur la clé USB)", s.Server)
	} else {
		if s.Key != "" {
			c.say("La clé d'installation de la clé USB est expirée. Crée-en une autre : page « À placer » de LabPulse.")
		}
		host, err := c.ask("Adresse du serveur", strings.TrimPrefix(s.Server, "https://"), checkHost)
		if err != nil {
			return err
		}
		key, err := c.ask("Clé d'installation (commence par LP1.)", "", func(k string) error {
			if !strings.HasPrefix(k, "LP1.") || strings.ContainsAny(k, " \t") {
				return errors.New("la clé entière commence par LP1, sans espace")
			}
			return nil
		})
		if err != nil {
			return err
		}
		s.Server, s.Key, s.Expires = "https://"+host, key, c.now().Add(24*time.Hour)
	}
	if err := c.reach(s.Server); err != nil {
		return err
	}
	c.say("Le serveur répond.")

	c.title("le nom de ce poste")
	c.say("Colle une étiquette avec ce nom sur le PC. Écris « aucun » pour le choisir plus tard dans LabPulse.")
	code, err := c.ask("Nom du poste", s.nextCode(), func(x string) error {
		if x = strings.ToUpper(x); x != "AUCUN" && !codePattern.MatchString(x) {
			return errors.New("le nom ressemble à S1-PC07")
		}
		return nil
	})
	if err != nil {
		return err
	}
	code = strings.ToUpper(code)

	c.title("l'installation")
	args := []string{"install", "-server", s.Server, "-key", s.Key}
	if code != "AUCUN" {
		args = append(args, "-code", code)
	}
	if err := c.start(nil, c.out, c.agent, args...); err != nil {
		return errors.New("l'agent n'a pas pu être installé : lis le message au-dessus")
	}
	if code != "AUCUN" {
		s.follow(code)
	}
	if err := s.save(c.kit); err != nil {
		c.say("La clé USB est protégée : il faudra redonner les réglages sur le prochain PC.")
	}
	c.say("\nC'est fini pour ce PC. Il apparaît dans LabPulse en moins d'une minute.")
	if next := s.nextCode(); next != "" {
		c.say("Prochain poste proposé : %s", next)
	}
	return nil
}
