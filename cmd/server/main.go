// Command server is the LabPulse server and its local administration tool.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"labpulse/internal/server"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

const usage = `Usage:
  server serve                                  start the server
  server create-admin -email E -name N          create an administrator
  server reset-totp -email E                    remove the second factor of an account
  server add-room -code S1 -name "Salle 1"      create a room
  server enroll-token [-uses N]                 let N computers join during 24 hours
  server devices                                list the computers
  server trial [-days 7]                        figures of the last days
  server revoke -code C                         refuse a computer from now on
  server healthcheck                            check a running server`

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("missing command\n" + usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	email := flags.String("email", "", "email address")
	name := flags.String("name", "", "display name")
	code := flags.String("code", "", "room or device code")
	uses := flags.Int("uses", 1, "number of computers")
	columns := flags.Int("columns", 6, "seats per row")
	rows := flags.Int("rows", 5, "number of rows")
	days := flags.Int("days", 7, "number of days")
	quiet := flags.Bool("quiet", false, "print only the key")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := platform.LoadConfig()
	if err != nil {
		return err
	}
	if args[0] == "healthcheck" {
		return healthcheck(ctx, cfg)
	}

	db, err := platform.OpenDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	applied, err := db.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if applied > 0 {
		slog.Info("migrations applied", "count", applied)
	}
	app, err := server.New(db, platform.SystemClock{}, cfg)
	if err != nil {
		return err
	}

	switch args[0] {
	case "serve":
		if os.Getenv("LABPULSE_STOP_WITH_STDIN") == "true" {
			// Windows has no polite signal for a program without a window.
			var stop context.CancelFunc
			ctx, stop = context.WithCancel(ctx)
			defer stop()
			go func() { _, _ = io.Copy(io.Discard, os.Stdin); stop() }()
		}
		return serve(ctx, cfg, app)
	case "create-admin":
		password, err := readPassword()
		if err != nil {
			return err
		}
		user, err := app.Auth.CreateUser(ctx, nil, auth.NewUser{
			Email: *email, DisplayName: *name, Role: auth.RoleAdmin, Password: password,
		})
		if err != nil {
			return err
		}
		fmt.Println("Administrateur créé :", user.Email)
		return nil
	case "reset-totp":
		if err := app.Auth.ResetTOTP(ctx, *email); err != nil {
			return err
		}
		fmt.Println("Double authentification supprimée. Elle sera redemandée à la prochaine connexion d'un administrateur.")
		return nil
	case "add-room":
		if _, err := app.Devices.AddRoom(ctx, nil, devices.Room{Code: *code, Name: *name, Columns: *columns, Rows: *rows}); err != nil {
			return err
		}
		fmt.Println("Salle créée.")
		return nil
	case "enroll-token":
		return enrollToken(ctx, cfg, app, *uses, *quiet)
	case "devices":
		return listDevices(ctx, app)
	case "trial":
		return trial(ctx, app, *days)
	case "revoke":
		if err := app.Devices.Revoke(ctx, *code); err != nil {
			return err
		}
		fmt.Println("Poste refusé. Pour le remettre en service, réinstalle l'agent avec une nouvelle clé.")
		return nil
	default:
		return errors.New("unknown command\n" + usage)
	}
}

func serve(ctx context.Context, cfg platform.Config, app *server.App) error {
	srv := &http.Server{
		Addr: cfg.ListenAddr, Handler: app.Handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	// Partitions must exist before the first measure arrives.
	if err := app.Ingest.Maintain(ctx); err != nil {
		return fmt.Errorf("partitions: %w", err)
	}
	if err := app.Devices.Start(ctx); err != nil {
		return err
	}
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	workDone := make(chan struct{})
	go func() { app.Run(workCtx); close(workDone) }()
	defer func() { stopWork(); <-workDone }()
	srv.RegisterOnShutdown(app.Devices.CloseStreams)
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("server started", "address", cfg.ListenAddr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("server stopping")
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return srv.Shutdown(stopCtx)
}

func healthcheck(ctx context.Context, cfg platform.Config) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	port := cfg.ListenAddr[strings.LastIndex(cfg.ListenAddr, ":"):]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+port+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("unhealthy: %s", res.Status)
	}
	return nil
}

// readPassword asks twice on a terminal, or reads one line from a pipe.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd()) //nolint:gosec // a file descriptor fits in an int.
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	ask := func(label string) (string, error) {
		fmt.Print(label)
		b, err := term.ReadPassword(fd)
		fmt.Println()
		return string(b), err
	}
	first, err := ask("Mot de passe (12 caractères minimum) : ")
	if err != nil {
		return "", err
	}
	second, err := ask("Encore une fois : ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("les deux mots de passe sont différents")
	}
	return first, nil
}
