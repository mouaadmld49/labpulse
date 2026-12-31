package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"text/tabwriter"
	"time"

	"labpulse/internal/protocol"
	"labpulse/internal/server"
	"labpulse/internal/server/platform"
)

func enrollToken(ctx context.Context, cfg platform.Config, app *server.App, uses int, quiet bool) error {
	key := protocol.EnrollmentKey{}
	if cfg.CAURL != "" {
		var err error
		if key.CAFingerprint, err = caFingerprint(ctx, cfg.CAURL); err != nil {
			return fmt.Errorf("certificate authority: %w", err)
		}
	}
	var err error
	if key.Token, err = app.Devices.CreateToken(ctx, uses); err != nil {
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

// caFingerprint reads the authority over the private container network. Its
// SHA-256 then travels in the enrolment key, which the technician carries.
func caFingerprint(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(body)
	if res.StatusCode != http.StatusOK || block == nil {
		return "", errors.New("no certificate at " + url)
	}
	sum := sha256.Sum256(block.Bytes)
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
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
