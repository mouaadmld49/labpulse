package main

import (
	"bytes"
	"encoding/json"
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

type serverSetup struct {
	*dialog
	kit   string
	home  string // where LabPulse is installed
	start runner
	now   func() time.Time
	ip    func() string
}

func newServerSetup(d *dialog, kit string) *serverSetup {
	return &serverSetup{dialog: d, kit: kit, home: "/opt/labpulse", start: execute, now: time.Now, ip: ownAddress}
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
	return s.start(stdin, s.out, filepath.Join(s.home, "labpulse"), args...)
}

func (s *serverSetup) run() error {
	if err := missing(filepath.Join(s.kit, "install.sh")); err != nil {
		return err
	}
	s.total = 6
	for _, step := range []func() error{s.clock, s.programs, s.account, s.backups, s.room, s.computers} {
		if err := step(); err != nil {
			return err
		}
	}
	s.say("\nLe serveur est prêt : https://%s", s.value("LABPULSE_HOST"))
	s.say("Le navigateur affiche un avertissement au premier accès : c'est normal, voir INSTALL.md, partie 4.")
	return nil
}

func (s *serverSetup) clock() error {
	s.title("l'heure du serveur")
	good, err := s.yes("Il est " + s.now().Format("15:04, le 02/01/2006") + " (heure " + s.now().Format("MST") + "). Est-ce juste ?")
	if err != nil || good {
		return err
	}
	at, err := s.ask("Date et heure justes, comme 2027-01-15 09:30", "", func(x string) error {
		if _, err := time.Parse("2006-01-02 15:04", x); err != nil {
			return errors.New("écris l'année, le mois, le jour, puis l'heure : 2027-01-15 09:30")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.start(nil, s.out, "timedatectl", "set-ntp", "false"); err != nil {
		return err
	}
	return s.start(nil, s.out, "timedatectl", "set-time", at+":00")
}

func (s *serverSetup) programs() error {
	s.title("LabPulse")
	version, err := os.ReadFile(filepath.Join(s.kit, "VERSION"))
	if err != nil {
		return err
	}
	install := []string{filepath.Join(s.kit, "install.sh")}
	switch installed := s.value("LABPULSE_VERSION"); installed {
	case strings.TrimSpace(string(version)):
		s.say("LabPulse %s est déjà installé.", installed)
		s.say("Son code de récupération est dans %s : garde-le aussi sur papier.", filepath.Join(s.home, "recovery-code"))
		return s.labpulse(nil, "start")
	case "":
		s.say("Cette adresse sera imprimée sur les étiquettes QR : elle ne doit plus jamais changer.")
		s.say("Demande une adresse IP fixe à l'école, ou un nom de domaine.")
		host, err := s.ask("Adresse de ce serveur", s.ip(), checkHost)
		if err != nil {
			return err
		}
		install = append(install, host)
	default:
		s.say("Mise à jour de la version %s vers la version %s. Les données restent.", installed, strings.TrimSpace(string(version)))
		return s.start(nil, s.out, "sh", install...)
	}
	if err := s.start(nil, s.out, "sh", install...); err != nil {
		return errors.New("l'installation a échoué : lis le message au-dessus")
	}
	code, err := os.ReadFile(filepath.Join(s.home, "recovery-code"))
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

// disk is one line of lsblk.
type disk struct {
	Path        string   `json:"path"`
	Size        string   `json:"size"`
	FSType      string   `json:"fstype"`
	Label       string   `json:"label"`
	Mountpoints []string `json:"mountpoints"`
}

const backupMount = "/mnt/labpulse-sauvegarde"

// candidates removes the system's own partitions and the installation stick.
func candidates(lsblk []byte, kit string) ([]disk, error) {
	var list struct {
		BlockDevices []disk `json:"blockdevices"`
	}
	if err := json.Unmarshal(lsblk, &list); err != nil {
		return nil, err
	}
	var out []disk
next:
	for _, d := range list.BlockDevices {
		switch d.FSType {
		case "ext4", "ext3", "xfs", "btrfs", "vfat", "exfat", "ntfs":
		default:
			continue // not formatted, or part of something else
		}
		for _, m := range d.Mountpoints {
			system := m == "/" || m == "[SWAP]"
			for _, p := range []string{"/boot", "/usr", "/var", "/home", "/opt"} {
				system = system || m == p || strings.HasPrefix(m, p+"/")
			}
			if m != "" && (system || kit == m || strings.HasPrefix(kit, strings.TrimSuffix(m, "/")+"/")) {
				continue next
			}
		}
		out = append(out, d)
	}
	return out, nil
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
		var raw bytes.Buffer
		if err := s.start(nil, &raw, "lsblk", "--json", "--list", "--output", "PATH,SIZE,FSTYPE,LABEL,MOUNTPOINTS"); err != nil {
			return err
		}
		disks, err := candidates(raw.Bytes(), s.kit)
		if err != nil {
			return err
		}
		if len(disks) == 0 {
			s.say("Aucun disque utilisable. S'il est branché, il n'est peut-être pas formaté.")
			continue
		}
		for i, d := range disks {
			note := ""
			if len(d.Mountpoints) > 0 && d.Mountpoints[0] == backupMount {
				note = " (déjà choisi)"
			}
			s.say("  %d. %s  %s  %s%s", i+1, d.Path, d.Size, d.Label, note)
		}
		n, err := s.number("Numéro du disque, ou 0 pour chercher encore", "", 0, len(disks))
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if s.labpulse(nil, "backup-disk", disks[n-1].Path) == nil {
			return nil
		}
		s.say("Ce disque n'a pas pu être utilisé. Choisis-en un autre.")
	}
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
	if err := s.start(nil, &out, filepath.Join(s.home, "labpulse"), "key", strconv.Itoa(count)); err != nil {
		return errors.New("la clé n'a pas pu être créée")
	}
	key := keyPattern.FindString(out.String())
	if key == "" {
		return errors.New("la réponse du serveur ne contient pas de clé")
	}
	x := loadSettings(s.kit)
	x.Server, x.Key, x.Expires = "https://"+s.value("LABPULSE_HOST"), key, s.now().Add(24*time.Hour)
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

func (s *serverSetup) value(name string) string {
	data, err := os.ReadFile(filepath.Join(s.home, ".env")) //nolint:gosec // our own folder.
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
