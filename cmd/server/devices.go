package main

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"labpulse/internal/server"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

func enrollToken(ctx context.Context, cfg platform.Config, app *server.App, uses int, quiet bool) error {
	key, err := app.Devices.EnrollmentKey(ctx, nil, devices.Address{PublicURL: cfg.PublicURL, CAURL: cfg.CAURL}, uses)
	if err != nil {
		return err
	}
	if quiet {
		fmt.Println(key)
		return nil
	}
	fmt.Printf(`Clé valable 24 heures, pour %d poste(s). Elle ne sera plus affichée.

%s

Sur un PC Windows, dans PowerShell ouvert en tant qu'administrateur :

.\labpulse-agent.exe install -server %s -key %s

Sur un PC Linux :

sudo ./labpulse-agent install -server %s -key %s

Pour donner tout de suite son code au poste, ajoute par exemple : -code S1-PC07
`, uses, key, cfg.PublicURL, key, cfg.PublicURL, key)
	return nil
}

func listDevices(ctx context.Context, app *server.App) error {
	list, err := app.Devices.List(ctx)
	if err != nil {
		return err
	}
	number := func(v *float32, unit string) string {
		if v == nil {
			return "non disponible"
		}
		return fmt.Sprintf("%.0f %s", *v, unit)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "POSTE\tCODE COURT\tSYSTÈME\tDERNIER CONTACT\tCPU\tRAM\tTEMPÉRATURE\tREMARQUE")
	for _, d := range list {
		code, seen, note := d.Code, "jamais", ""
		if code == "" {
			code = "à placer"
		}
		if d.LastSeenAt != nil {
			seen = "il y a " + time.Since(*d.LastSeenAt).Round(time.Second).String()
		}
		switch {
		case d.DuplicateSince != nil:
			note = "identité utilisée par deux PC"
		case d.GoodbyeReason != "":
			note = "arrêt annoncé"
		case d.ClockOffset.Abs() > time.Minute:
			note = "horloge fausse de " + d.ClockOffset.Round(time.Minute).String()
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", code, d.ShortCode, d.OS, seen,
			number(d.CPU, "%"), number(d.RAM, "%"), number(d.Temperature, "°C"), note)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Println(len(list), "poste(s)")
	return nil
}
