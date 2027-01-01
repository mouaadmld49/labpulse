// Command release signs the agents. It runs on the developer's computer only: the
// private key must never be copied to a server, nor to the repository.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"labpulse/internal/signing"
)

const usage = `Usage:
  release keygen -key FILE -public FILE                      create the two halves of a signing key
  release sign -key FILE -system S -version V -in FILE -out DIR -public FILE   sign an agent`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("missing command\n" + usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	key := flags.String("key", "", "private key file")
	public := flags.String("public", "", "public key file")
	system := flags.String("system", "", "windows or linux")
	version := flags.String("version", "", "version, such as 1.2.3")
	in := flags.String("in", "", "program to sign")
	out := flags.String("out", "", "destination folder")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		return signing.NewKey(*key, *public)
	case "sign":
		return signing.Sign(*key, *public, *system, *version, *in, *out)
	default:
		return errors.New("unknown command\n" + usage)
	}
}
