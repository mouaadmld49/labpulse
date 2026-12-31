package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// settings travels on the USB stick, from the server to each computer, so that
// nobody has to type the key. The key stops working after 24 hours.
type settings struct {
	Server  string    `json:"server"`
	Key     string    `json:"key"`
	Room    string    `json:"room"`
	Next    int       `json:"next"` // number of the next computer
	Expires time.Time `json:"expires"`
}

const settingsFile = "poste.json"

func loadSettings(dir string) settings {
	var s settings
	if data, err := os.ReadFile(filepath.Join(dir, settingsFile)); err == nil { //nolint:gosec // our own folder.
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (s settings) save(dir string) error {
	data, err := json.MarshalIndent(s, "", "  ") //nolint:gosec // the key is meant to travel.
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, settingsFile), data, 0o600) //nolint:gosec // our own folder.
}

func (s settings) usable(now time.Time) bool {
	return s.Server != "" && s.Key != "" && now.Before(s.Expires)
}

var (
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)
	roomPattern = regexp.MustCompile(`^[A-Z0-9]{1,10}$`)
	codePattern = regexp.MustCompile(`^[A-Z0-9]{1,10}-[A-Z0-9]{1,10}$`)
)

func checkHost(s string) error {
	if !hostPattern.MatchString(s) || strings.Contains(s, "..") {
		return errors.New("l'adresse ressemble à 192.168.1.10 ou à labpulse.ecole.ma")
	}
	if ip := net.ParseIP(s); ip != nil && ip.IsLoopback() || s == "localhost" {
		return errors.New("les autres PC ne pourraient pas utiliser cette adresse")
	}
	// Only digits and dots: it must then be a complete address.
	if strings.Trim(s, "0123456789.") == "" && net.ParseIP(s) == nil {
		return errors.New("cette adresse IP est incomplète ou fausse")
	}
	return nil
}

func checkRoom(s string) error {
	if !roomPattern.MatchString(s) {
		return errors.New("de 1 à 10 lettres majuscules ou chiffres, comme S1")
	}
	return nil
}

func checkFilled(s string) error {
	if s == "" || len(s) > 100 {
		return errors.New("cette réponse est nécessaire (100 caractères au plus)")
	}
	return nil
}

func checkEmail(s string) error {
	name, domain, ok := strings.Cut(s, "@")
	if !ok || name == "" || !strings.Contains(domain, ".") || strings.ContainsAny(s, " \t") {
		return errors.New("une adresse e-mail ressemble à toi@ecole.ma")
	}
	return nil
}

func (s settings) nextCode() string {
	if s.Room == "" {
		return ""
	}
	return fmt.Sprintf("%s-PC%02d", s.Room, max(1, s.Next))
}

// follow prepares the name of the next computer: S1-PC07 is followed by S1-PC08.
func (s *settings) follow(code string) {
	room, seat, _ := strings.Cut(code, "-")
	digits := strings.TrimPrefix(seat, "PC")
	n := 0
	if _, err := fmt.Sscanf(digits, "%d", &n); err != nil || digits == seat {
		return // another way of naming: nothing to guess
	}
	s.Room, s.Next = room, n+1
}
