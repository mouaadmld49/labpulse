package winserver

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc/mgr"
)

const databaseSettings = `
# Added by LabPulse.
listen_addresses = '127.0.0.1'
port = %d
logging_collector = on
log_filename = 'postgresql-%%a.log'
log_truncate_on_rotation = on
log_rotation_age = 1d
log_rotation_size = 0
`

// Install installs LabPulse from the kit, updates it, or finishes an installation
// that was interrupted. The data are never touched once an installation is complete.
func (l Layout) Install(kit, host string, out io.Writer) error {
	say := func(text string) { _, _ = fmt.Fprintln(out, text) }
	raw, err := os.ReadFile(filepath.Join(kit, "VERSION"))
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(raw))
	s, err := l.Load()
	fresh := errors.Is(err, ErrNotInstalled) || (err == nil && s.Version == "")
	if err != nil && !fresh {
		return err
	}
	if fresh {
		if host == "" {
			return errors.New("indique l'adresse du serveur")
		}
		if err := errors.Join(deleteService(serverService), deleteService(databaseService), portsAreFree()); err != nil {
			return err
		}
		s = NewSettings("", host)
	} else {
		say("Sauvegarde avant la mise à jour…")
		if err := l.Backup(); err != nil {
			say("Attention : " + err.Error())
		}
	}

	say("1/4 Copie des programmes…")
	if err := Stop(); err != nil {
		return err
	}
	if err := l.copyPrograms(kit); err != nil {
		return err
	}
	if fresh {
		say("2/4 Création de la base de données…")
		if err := l.create(s); err != nil {
			return err
		}
	} else {
		say("2/4 Les données restent en place.")
	}
	if err := CopyDir(filepath.Join(kit, "updates"), l.File("updates")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	say("3/4 Services et pare-feu…")
	if err := l.services(); err != nil {
		return err
	}
	if err := startService(databaseService); err != nil {
		return err
	}
	if err := l.database(s); err != nil {
		return err
	}
	s.Version = version
	if err := l.Save(s); err != nil {
		return err
	}
	shortcut := filepath.Join(os.Getenv("PUBLIC"), "Desktop", "LabPulse.url")
	_ = os.WriteFile(shortcut, []byte("[InternetShortcut]\r\nURL=https://"+s.Host+"\r\n"), 0o644) //nolint:gosec // only a convenience, for everybody

	say("4/4 Démarrage…")
	if err := l.Start(); err != nil {
		return err
	}
	say("\nLabPulse " + version + " est prêt : https://" + s.Host)
	return nil
}

// portsAreFree names the program that is in the way.
func portsAreFree() error {
	for _, port := range []string{"443", "80"} {
		c, err := net.Listen("tcp", ":"+port) //nolint:gosec,noctx // closed at once: only to know whether it is free
		if err == nil {
			_ = c.Close()
			continue
		}
		who, _ := call(nil, "powershell", "-NoProfile", "-Command",
			"(Get-Process -Id (Get-NetTCPConnection -State Listen -LocalPort "+port+" | Select-Object -First 1).OwningProcess).ProcessName")
		return fmt.Errorf("le port %s est déjà utilisé par « %s ». Arrête ou supprime ce programme : ce PC doit servir de serveur à LabPulse seulement. « System » veut souvent dire que le serveur web de Windows (IIS) est activé", port, who)
	}
	return nil
}

func (l Layout) copyPrograms(kit string) error {
	from := filepath.Join(kit, "server")
	if _, err := os.Stat(filepath.Join(from, "server.exe")); err != nil {
		return errors.New("le dossier « server » est absent : copie le dossier complet sur la clé USB")
	}
	var err error
	for range 10 { // a program that just stopped stays locked for a moment
		if err = CopyDir(from, l.Programs); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return err
}

// create makes the folders and an empty database. Only called when no complete
// installation exists.
func (l Layout) create(s Settings) error {
	if err := os.MkdirAll(l.Data, 0o700); err != nil {
		return err
	}
	if err := protect(l.Data, sidLocalService+":(OI)(CI)M"); err != nil {
		return err
	}
	if err := l.Save(s); err != nil { // without a version: not complete yet
		return err
	}
	for _, name := range []string{"caddy", "logs", "updates", "tmp", "backups"} {
		if err := os.MkdirAll(l.File(name), 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(l.File(RecoveryFile), []byte(NewRecoveryCode()+"\r\n"), 0o600); err != nil {
		return err
	}
	db := l.File("db")
	if err := os.RemoveAll(db); err != nil { // left by an interrupted installation
		return err
	}
	if err := os.MkdirAll(db, 0o700); err != nil {
		return err
	}
	// initdb gives up its administrator rights: it only has those of the person.
	me, err := currentUser()
	if err != nil {
		return err
	}
	if err := protect(db, me+":(OI)(CI)F"); err != nil {
		return err
	}
	password, err := os.CreateTemp("", "labpulse")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(password.Name()) }()
	_, err = password.WriteString(s.DBPassword)
	if err := errors.Join(err, password.Close()); err != nil {
		return err
	}
	if _, err := call(nil, l.Postgres("initdb.exe"), "-D", db, "-U", "labpulse", "-E", "UTF8", "--locale=C",
		"--locale-provider=builtin", "--builtin-locale=C.UTF-8", "-A", "scram-sha-256", "--pwfile="+password.Name()); err != nil {
		return err
	}
	conf, err := os.OpenFile(filepath.Join(db, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(conf, databaseSettings, DatabasePort)
	if err := errors.Join(err, conf.Close()); err != nil {
		return err
	}
	// From now on, only PostgreSQL. /T also changes the files already made.
	if _, err := call(nil, "icacls", db, "/grant:r", sidNetworkService+":(OI)(CI)F", "/T", "/Q"); err != nil {
		return err
	}
	_, err = call(nil, "icacls", db, "/remove:g", me, "/T", "/Q")
	return err
}

// services registers what is missing.
func (l Layout) services() error {
	missing, err := withService(databaseService, func(*mgr.Mgr, *mgr.Service) error { return nil })
	if err != nil {
		return err
	}
	if missing {
		if _, err := call(nil, l.Postgres("pg_ctl.exe"), "register", "-N", databaseService, "-U", `NT AUTHORITY\NetworkService`, "-D", l.File("db"), "-S", "auto"); err != nil {
			return err
		}
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	missing, err = withService(serverService, func(*mgr.Mgr, *mgr.Service) error { return nil })
	if err != nil {
		return err
	}
	if missing {
		s, err := m.CreateService(serverService, l.Program("labpulse.exe"), mgr.Config{
			DisplayName: "LabPulse Server", Description: "Serveur de surveillance des salles informatiques.",
			StartType: mgr.StartAutomatic, ServiceStartName: `NT AUTHORITY\LocalService`, Dependencies: []string{databaseService},
		}, "service")
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		restart := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 5 * time.Second}
		if err := errors.Join(s.SetRecoveryActions([]mgr.RecoveryAction{restart, restart, restart}, 86400), s.SetRecoveryActionsOnNonCrashFailures(true)); err != nil {
			return err
		}
	}
	_, _ = call(nil, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallRule) // absent the first time
	_, err = call(nil, "netsh", "advfirewall", "firewall", "add", "rule", "name="+firewallRule, "dir=in", "action=allow", "protocol=TCP",
		"localport=80,443", "program="+l.Program("caddy.exe"))
	return err
}

// database creates the empty database, if it is missing.
func (l Layout) database(s Settings) error {
	env := l.dbEnv(s)
	var found string
	var err error
	for range 60 {
		if found, err = call(env, l.Postgres("psql.exe"), "-d", "postgres", "-qAtc", "SELECT count(*) FROM pg_database WHERE datname='labpulse'"); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil || found == "1" {
		return err
	}
	_, err = call(env, l.Postgres("createdb.exe"), "labpulse")
	return err
}

// Uninstall removes the programs. The data stay, unless everything is true.
func (l Layout) Uninstall(everything bool) error {
	err := errors.Join(deleteService(serverService), deleteService(databaseService))
	if err != nil {
		return err
	}
	_, _ = call(nil, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallRule)
	_ = os.Remove(filepath.Join(os.Getenv("PUBLIC"), "Desktop", "LabPulse.url"))
	for range 10 {
		if err = os.RemoveAll(l.Programs); err == nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if everything {
		err = errors.Join(err, os.RemoveAll(l.Data))
	}
	return err
}
