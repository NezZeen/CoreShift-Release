package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"coreshift/engine/internal/linkkey"
)

// defaultIdentityFile is where the owner's secret identities live, outside
// the repository; the packaging scripts read it (packaging/linkkey.ps1).
func defaultIdentityFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".coreshift", "link-identity.txt"), nil
}

func linkkeyCmd(args []string) error {
	if len(args) == 0 || args[0] != "init" {
		return errors.New("usage: coreshift-release linkkey init [-file FILE] [-recipients FILE]")
	}
	fs := flag.NewFlagSet("linkkey init", flag.ExitOnError)
	file := fs.String("file", "", "the file of secret identities (default ~/.coreshift/link-identity.txt)")
	rec := fs.String("recipients", "", "also write the public recipients to this file")
	fs.Parse(args[1:])
	if *file == "" {
		f, err := defaultIdentityFile()
		if err != nil {
			return err
		}
		*file = f
	}
	recipients, err := initIdentities(*file)
	if err != nil {
		return err
	}
	out := strings.Join(recipients, "\n") + "\n"
	if *rec != "" {
		header := "# CoreShift's public keys for encrypted links and subscriptions (age).\n" +
			"# age1… is a classic key (short links); age1pq1… a hybrid post-quantum one (long links).\n" +
			"# Public: committing this file is fine. The secret identities are not in the repository.\n"
		if err := os.WriteFile(*rec, []byte(header+out), 0o644); err != nil {
			return err
		}
	}
	fmt.Print(out)
	return nil
}

// initIdentities makes the identity file if there is none, and returns the
// public recipients of what it holds. It prints and returns nothing secret.
func initIdentities(file string) ([]string, error) {
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		x, err := age.GenerateX25519Identity()
		if err != nil {
			return nil, err
		}
		pq, err := age.GenerateHybridIdentity()
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return nil, err
		}
		body := "# CoreShift's secret keys for encrypted links. Keep out of the repository.\n" + x.String() + "\n" + pq.String() + "\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "AGE-SECRET-KEY-PQ-1"):
			id, err := age.ParseHybridIdentity(line)
			if err != nil {
				return nil, errors.New("a hybrid identity in the file is damaged")
			}
			out = append(out, id.Recipient().String())
		case strings.HasPrefix(line, "AGE-SECRET-KEY-1"):
			id, err := age.ParseX25519Identity(line)
			if err != nil {
				return nil, errors.New("an identity in the file is damaged")
			}
			out = append(out, id.Recipient().String())
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("the file holds no identities")
	}
	return out, nil
}

func cryptLink(args []string) error {
	fs := flag.NewFlagSet("crypt-link", flag.ExitOnError)
	url := fs.String("url", "", "the subscription URL (default: standard input)")
	pq := fs.Bool("pq", false, "encrypt to the post-quantum key (a link several times longer)")
	rec := fs.String("recipients", "", "file of public recipients (default packaging/link-recipients.txt, looked up from here)")
	fs.Parse(args)
	u := strings.TrimSpace(*url)
	if u == "" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return err
		}
		u = strings.TrimSpace(string(b))
	}
	if u == "" {
		return errors.New("give the subscription URL with -url or on standard input")
	}
	file := *rec
	if file == "" {
		var err error
		if file, err = findRecipients(); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var classic, hybrid string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "age1pq1") && hybrid == "":
			hybrid = line
		case strings.HasPrefix(line, "age1") && !strings.HasPrefix(line, "age1pq1") && classic == "":
			classic = line
		}
	}
	// age does not put classic and post-quantum recipients in one file, so
	// one is chosen; any of CoreShift's identities opens it.
	r := classic
	if *pq {
		r = hybrid
	}
	if r == "" {
		return fmt.Errorf("%s has no recipient for this: run coreshift-release linkkey init -recipients %s", file, file)
	}
	link, err := linkkey.MakeLink(u, r)
	if err != nil {
		return err
	}
	fmt.Println(link)
	return nil
}

// findRecipients looks for packaging/link-recipients.txt from the current
// folder upwards.
func findRecipients() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, "packaging", "link-recipients.txt")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errors.New("packaging/link-recipients.txt not found: pass -recipients FILE")
		}
		dir = up
	}
}
