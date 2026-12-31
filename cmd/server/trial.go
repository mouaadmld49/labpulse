package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"labpulse/internal/server"
)

// trial prints the figures of a real installation. Explained in docs/ESSAI.md.
func trial(ctx context.Context, app *server.App, days int) error {
	if days < 1 || days > 7 {
		return errors.New("choisis entre 1 et 7 jours : les minutes plus anciennes sont effacées")
	}
	morocco, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		return err
	}
	now := time.Now()
	t, err := app.Trial(ctx, now.AddDate(0, 0, -days), now)
	if err != nil {
		return err
	}
	fmt.Printf("Mesures des %d derniers jours\n\n", days)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "POSTE\tMINUTES REÇUES\tDONT RATTRAPÉES\tEN ATTENTE")
	for _, c := range t.Computers {
		_, _ = fmt.Fprintf(w, "%s\t%d\t%d\t%d\n", c.Label, c.Received, c.Late, c.Waiting)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Printf("\nSilences de moins de 6 heures : %d\n", len(t.Silences))
	for _, s := range t.Silences {
		fmt.Printf("  %s à %s (%d min) : %s\n", s.From.In(morocco).Format("02/01 15:04"), s.To.In(morocco).Format("15:04"),
			int(s.To.Sub(s.From).Minutes()), strings.Join(s.Labels, ", "))
	}
	fmt.Printf("\nAlertes « poste injoignable » : %d, dont %d finies en moins de 10 minutes\n", t.Unreachable, t.Short)
	return nil
}
