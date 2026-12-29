package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// Secrets are never the value of a flag, because other users can see those in
// the process list and shells keep them in their history. Errors about them
// don't quote what was given, which may be the secret by mistake.

func addSecretFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.Bool("ask-secret", false, "ask for the secret to sign requests with, without showing it")
	f.String("secret-file", "", "read the secret from this `file`, or from stdin for -")
	f.String("secret-env", "", "take the secret from the environment `variable` with this name")
	f.Bool("generate-secret", false, "make a new secret and print it once, on stderr")
	f.StringArray("ask-header", nil, "ask for the value of the request header with this `name`, without showing it")
	f.String("header-file", "", "read request headers from this `file`, or from stdin for -; one \"Name: value\" per line")
	f.StringArray("header-env", nil, "take a header's value from an environment variable: `name=variable`")
	completeFlag(cmd, "ask-header", nil)
	completeFlag(cmd, "header-env", nil)
}

// secret reads the secret from where the flags say. It is nil if they say
// nothing.
func (a *app) secret(cmd *cobra.Command) (secret *string, generated bool, err error) {
	var used []string
	for _, flag := range []string{"ask-secret", "secret-file", "secret-env", "generate-secret", "no-secret"} {
		if cmd.Flags().Changed(flag) {
			used = append(used, flag)
		}
	}
	if len(used) == 0 {
		return nil, false, nil
	}
	if len(used) > 1 {
		return nil, false, &usageError{fmt.Sprintf("--%s and --%s can't be used together", used[0], used[1])}
	}
	if on, err := cmd.Flags().GetBool(used[0]); err == nil && !on { // --ask-secret=false
		return nil, false, nil
	}
	var value string
	switch used[0] {
	case "ask-secret":
		value, err = a.ask("Secret: ")
	case "secret-file":
		value, err = a.readText(*given(cmd, "secret-file"))
		var path *fs.PathError
		if errors.As(err, &path) {
			err = path.Err
		}
		value = strings.TrimSuffix(strings.TrimSuffix(value, "\n"), "\r")
	case "secret-env":
		value, err = environment(*given(cmd, "secret-env"))
	case "generate-secret":
		b := make([]byte, 32)
		_, _ = rand.Read(b) // never fails
		return new(hex.EncodeToString(b)), true, nil
	case "no-secret":
		return &value, false, nil
	}
	if err == nil && value == "" {
		err = errors.New("it is empty")
	}
	if err != nil {
		return nil, false, wrap("reading the secret", err)
	}
	return &value, false, nil
}

// headers reads the headers from where the flags say.
func (a *app) headers(cmd *cobra.Command) (map[string]string, error) {
	headers := map[string]string{}
	add := func(name, value string) error {
		name = http.CanonicalHeaderKey(strings.TrimSpace(name))
		if _, twice := headers[name]; twice {
			return &usageError{fmt.Sprintf("the header %s is given twice", name)}
		}
		headers[name] = value
		return nil
	}

	if file := given(cmd, "header-file"); file != nil {
		if from := given(cmd, "secret-file"); *file == "-" && from != nil && *from == "-" {
			return nil, &usageError{"--secret-file and --header-file can't both read stdin"}
		}
		text, err := a.readText(*file)
		if err != nil {
			return nil, fmt.Errorf("reading the headers: %w", err)
		}
		for i, line := range strings.Split(text, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			name, value, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf(`reading the headers: line %d isn't like "Name: value"`, i+1)
			}
			if err := add(name, strings.TrimSpace(value)); err != nil {
				return nil, err
			}
		}
	}
	fromEnv, _ := cmd.Flags().GetStringArray("header-env")
	for _, source := range fromEnv {
		name, variable, ok := strings.Cut(source, "=")
		if !ok {
			return nil, &usageError{"--header-env must be like Authorization=MY_VARIABLE"}
		}
		value, err := environment(variable)
		if err != nil {
			return nil, fmt.Errorf("reading a header: %w", err)
		}
		if err := add(name, value); err != nil {
			return nil, err
		}
	}
	asked, _ := cmd.Flags().GetStringArray("ask-header")
	for _, name := range asked {
		value, err := a.ask(name + ": ")
		if err == nil && value == "" {
			err = errors.New("it is empty")
		}
		if err != nil {
			return nil, wrap("reading the header "+name, err)
		}
		if err := add(name, value); err != nil {
			return nil, err
		}
	}
	return headers, nil
}

// wrap says what failed, except for usage errors, which do so themselves.
func wrap(doing string, err error) error {
	var usage *usageError
	if errors.As(err, &usage) {
		return err
	}
	return fmt.Errorf("%s: %w", doing, err)
}

func environment(variable string) (string, error) {
	value := os.Getenv(variable)
	if value == "" {
		return "", errors.New("there is no environment variable with the given name, or it is empty")
	}
	if !utf8.ValidString(value) {
		return "", errors.New("the environment variable isn't UTF-8 text")
	}
	return value, nil
}

// ask reads something that isn't shown while it is typed.
func (a *app) ask(prompt string) (string, error) {
	if !a.interactive {
		return "", &usageError{"there is no terminal to ask on. Use a file or an environment variable"}
	}
	fmt.Fprint(a.errOut, cleanLine(prompt))
	value, err := a.readHidden()
	fmt.Fprintln(a.errOut)
	if err == nil && !utf8.ValidString(value) {
		err = errors.New("it isn't UTF-8 text")
	}
	return value, err
}
