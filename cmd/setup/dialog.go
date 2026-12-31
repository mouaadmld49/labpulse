package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// dialog asks questions in a terminal. Answers can also come from a file, as in
// the tests.
type dialog struct {
	in    io.Reader
	out   io.Writer
	total int
	step  int
	fd    int // terminal of in, or -1
}

func newDialog() *dialog {
	d := &dialog{in: os.Stdin, out: os.Stdout, fd: -1}
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) { //nolint:gosec // a file descriptor fits in an int.
		d.fd = fd
	}
	return d
}

func (d *dialog) say(format string, args ...any) {
	_, _ = fmt.Fprintf(d.out, format+"\n", args...)
}

func (d *dialog) title(text string) {
	d.step++
	d.say("\n=== Étape %d sur %d : %s ===\n", d.step, d.total, text)
}

// line reads byte by byte: the programs started later share the same input.
func (d *dialog) line() (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for {
		n, err := d.in.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimSpace(b.String()), nil
			}
			b.WriteByte(one[0])
			continue
		}
		if errors.Is(err, io.EOF) && b.Len() > 0 {
			return strings.TrimSpace(b.String()), nil
		}
		if err != nil {
			return "", fmt.Errorf("installation interrompue : %w", err)
		}
	}
}

// ask repeats the question until check accepts the answer. An empty answer means
// proposed.
func (d *dialog) ask(question, proposed string, check func(string) error) (string, error) {
	for {
		if proposed != "" {
			_, _ = fmt.Fprintf(d.out, "%s [%s] : ", question, proposed)
		} else {
			_, _ = fmt.Fprintf(d.out, "%s : ", question)
		}
		answer, err := d.line()
		if err != nil {
			return "", err
		}
		if answer == "" {
			answer = proposed
		}
		if err := check(answer); err != nil {
			d.say("  %v", err)
			continue
		}
		return answer, nil
	}
}

func (d *dialog) yes(question string) (bool, error) {
	answer, err := d.ask(question+" (o/n)", "o", func(s string) error {
		if !strings.ContainsAny(strings.ToLower(s), "on") || len(s) > 3 {
			return errors.New("réponds par o (oui) ou n (non)")
		}
		return nil
	})
	return strings.HasPrefix(strings.ToLower(answer), "o"), err
}

func (d *dialog) number(question, proposed string, low, high int) (int, error) {
	answer, err := d.ask(question, proposed, func(s string) error {
		if n, err := strconv.Atoi(s); err != nil || n < low || n > high {
			return fmt.Errorf("donne un nombre entre %d et %d", low, high)
		}
		return nil
	})
	n, _ := strconv.Atoi(answer)
	return n, err
}

// password hides what is typed, when possible.
func (d *dialog) password() (string, error) {
	read := func(label string) (string, error) {
		_, _ = fmt.Fprint(d.out, label)
		if d.fd < 0 {
			return d.line()
		}
		b, err := term.ReadPassword(d.fd)
		d.say("")
		return string(b), err
	}
	for {
		first, err := read("Mot de passe (12 caractères minimum, rien ne s'affiche) : ")
		if err != nil {
			return "", err
		}
		if n := len([]rune(first)); n < 12 || n > 128 {
			d.say("  Il faut entre 12 et 128 caractères.")
			continue
		}
		second, err := read("Encore une fois : ")
		if err != nil {
			return "", err
		}
		if first == second {
			return first, nil
		}
		d.say("  Les deux mots de passe sont différents.")
	}
}
