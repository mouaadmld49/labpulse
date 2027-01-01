package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// serverSystem is what differs between Windows and Linux.
type serverSystem struct {
	needed   string                     // a file that the kit must contain
	tool     string                     // manages an installed server
	recovery string                     // file of the recovery code
	install  func(host string) []string // command that installs or updates
	// installed returns the version and the address, empty when there is none.
	installed func() (version, host string)
	prepare   func(*serverSetup) error // first step: clock, sleep
	disk      func(*serverSetup) error // asks for the disk of the backups
}

type serverSetup struct {
	*dialog
	serverSystem
	kit   string
	start runner
	now   func() time.Time
	ip    func() string
}

func newServerSetup(d *dialog, kit string) *serverSetup {
	return &serverSetup{dialog: d, serverSystem: thisSystem(kit), kit: kit, start: execute, now: time.Now, ip: ownAddress}
}

// ownAddress is the address used to reach the local network. Nothing is sent.
func ownAddress() string {
	c, err := net.Dial("udp", "192.0.2.1:9") //nolint:noctx // no packet leaves.
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	host, _, _ := net.SplitHostPort(c.LocalAddr().String())
	return host
}

func (s *serverSetup) labpulse(stdin io.Reader, args ...string) error {
	return s.start(stdin, s.out, s.tool, args...)
}

func (s *serverSetup) run() error {
	if err := missing(s.needed); err != nil {
		return err
	}
	s.total = 6
	for _, step := range []func() error{s.first, s.programs, s.account, s.backups, s.room, s.computers} {
		if err := step(); err != nil {
			return err
		}
	}
	_, host := s.installed()
	s.say("\nLe serveur est prêt : https://%s", host)
	s.say("Le navigateur affiche un avertissement au premier accès : c'est normal, continue quand même.")
	return nil
}

func (s *serverSetup) first() error { return s.prepare(s) }

func (s *serverSetup) programs() error {
	s.title("LabPulse")
	version, err := os.ReadFile(filepath.Join(s.kit, "VERSION"))
	if err != nil {
		return err
	}
	host := ""
	switch installed, _ := s.installed(); installed {
	case strings.TrimSpace(string(version)):
		s.say("LabPulse %s est déjà installé.", installed)
		s.say("Son code de récupération est dans %s : garde-le aussi sur papier.", s.recovery)
		return s.labpulse(nil, "start")
	case "":
		s.say("Cette adresse sera imprimée sur les étiquettes QR : elle ne doit plus jamais changer.")
		s.say("Demande une adresse IP fixe à l'école, ou un nom de domaine.")
		if host, err = s.ask("Adresse de ce serveur", s.ip(), checkHost); err != nil {
			return err
		}
	default:
		s.say("Mise à jour de la version %s vers la version %s. Les données restent.", installed, strings.TrimSpace(string(version)))
		command := s.install("")
		return s.start(nil, s.out, command[0], command[1:]...)
	}
	command := s.install(host)
	if err := s.start(nil, s.out, command[0], command[1:]...); err != nil {
		return errors.New("l'installation a échoué : lis le message au-dessus")
	}
	code, err := os.ReadFile(s.recovery)
	if err != nil {
		return err
	}
	end := strings.TrimSpace(string(code))
	end = end[max(0, len(end)-4):]
	_, err = s.ask("\nÉcris ce code de récupération sur papier. Pour vérifier, tape ses 4 derniers caractères", "", func(x string) error {
		if !strings.EqualFold(x, end) {
			return errors.New("ce n'est pas la fin du code affiché au-dessus")
		}
		return nil
	})
	return err
}

func (s *serverSetup) account() error {
	s.title("ton compte administrateur")
	if wanted, err := s.yes("Créer un compte administrateur ?"); err != nil || !wanted {
		return err
	}
	for {
		email, err := s.ask("Adresse e-mail", "", checkEmail)
		if err != nil {
			return err
		}
		name, err := s.ask("Ton nom", "", checkFilled)
		if err != nil {
			return err
		}
		password, err := s.password()
		if err != nil {
			return err
		}
		if s.labpulse(strings.NewReader(password+"\n"), "admin", email, name) == nil {
			return nil
		}
		if again, err := s.yes("Le compte n'a pas été créé : existe-t-il déjà ? Réessayer ?"); err != nil || !again {
			return err
		}
	}
}

func (s *serverSetup) backups() error {
	s.title("le disque des sauvegardes")
	s.say("Branche un disque externe déjà formaté. Ses fichiers ne seront pas effacés.")
	for {
		answer, err := s.ask("Appuie sur Entrée quand il est branché, ou écris « plus tard »", "continuer", func(string) error { return nil })
		if err != nil {
			return err
		}
		if strings.HasPrefix(strings.ToLower(answer), "plus") {
			s.say("Attention : sans disque externe, une panne du serveur ferait tout perdre. Relance ce programme pour le choisir.")
			return nil
		}
		if err := s.disk(s); !errors.Is(err, errAgain) {
			return err
		}
	}
}

var errAgain = errors.New("no disk was chosen")

// chooseDisk shows the disks and makes the first backup on the chosen one.
func (s *serverSetup) chooseDisk(names, lines []string) error {
	if len(names) == 0 {
		s.say("Aucun disque utilisable. S'il est branché, il n'est peut-être pas formaté.")
		return errAgain
	}
	for i, line := range lines {
		s.say("  %d. %s", i+1, line)
	}
	n, err := s.number("Numéro du disque, ou 0 pour chercher encore", "", 0, len(names))
	if err != nil {
		return err
	}
	if n == 0 {
		return errAgain
	}
	if s.labpulse(nil, "backup-disk", names[n-1]) != nil {
		s.say("Ce disque n'a pas pu être utilisé. Choisis-en un autre.")
		return errAgain
	}
	return nil
}

func (s *serverSetup) room() error {
	s.title("la salle")
	if wanted, err := s.yes("Créer une salle ?"); err != nil || !wanted {
		return err
	}
	code, err := s.ask("Code court de la salle", "S1", func(x string) error { return checkRoom(strings.ToUpper(x)) })
	if err != nil {
		return err
	}
	code = strings.ToUpper(code)
	name, err := s.ask("Nom de la salle", "Salle informatique "+strings.TrimLeft(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"), checkFilled)
	if err != nil {
		return err
	}
	if err := s.labpulse(nil, "room", code, name); err != nil {
		s.say("La salle n'a pas été créée : elle existe sans doute déjà. On continue.")
	}
	previous := loadSettings(s.kit)
	if previous.Room != code {
		previous.Next = 1
	}
	previous.Room = code
	s.keep(previous)
	return nil
}

var keyPattern = regexp.MustCompile(`LP1\.[A-Za-z0-9_.-]+`)

func (s *serverSetup) computers() error {
	s.title("la clé pour les postes")
	s.say("Cette clé sera écrite sur la clé USB. Elle fonctionne 24 heures : crée-la le jour de l'installation des postes.")
	if wanted, err := s.yes("Préparer l'installation des postes maintenant ?"); err != nil || !wanted {
		return err
	}
	count, err := s.number("Nombre de postes", "30", 1, 10000)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := s.start(nil, &out, s.tool, "key", strconv.Itoa(count)); err != nil {
		return errors.New("la clé n'a pas pu être créée")
	}
	key := keyPattern.FindString(out.String())
	if key == "" {
		return errors.New("la réponse du serveur ne contient pas de clé")
	}
	x := loadSettings(s.kit)
	_, host := s.installed()
	x.Server, x.Key, x.Expires = "https://"+host, key, s.now().Add(24*time.Hour)
	if !s.keep(x) {
		s.say("Clé à recopier sur chaque PC :\n\n%s", key)
	}
	s.say("\nSur chaque PC Windows : branche cette clé USB, puis double-clique sur Installer-LabPulse.exe.")
	return nil
}

func (s *serverSetup) keep(x settings) bool {
	if err := x.save(s.kit); err != nil {
		s.say("Impossible d'écrire sur la clé USB (%v).", err)
		return false
	}
	return true
}
