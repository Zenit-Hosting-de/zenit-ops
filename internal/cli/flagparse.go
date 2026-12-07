package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// newFlagSet returns a FlagSet that reports errors to stderr and never exits the process.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// parseInterspersed parses flags that may stand before, between or after positional
// arguments (stdlib flag stops at the first positional) and returns the positionals in order.
// Everything after a literal "--" is positional.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			args, rest = args[:i], args[i+1:]
			break
		}
		// "-m --" passes "--" as the value of -m; only a "--" in flag position ends the flags.
		if len(a) > 1 && a[0] == '-' && !strings.Contains(a, "=") {
			if f := fs.Lookup(strings.TrimLeft(a, "-")); f != nil {
				if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
					i++
				}
			}
		}
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return append(pos, rest...), nil
		}
		// The old parsers rejected every token starting with "-", including a lone "-".
		if fs.Arg(0) == "-" {
			err := errors.New("bad flag syntax: -")
			fmt.Fprintln(fs.Output(), err)
			return nil, err
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// decimalInt is an int flag value parsed like strconv.Atoi; flag.IntVar would read "010" as octal 8.
type decimalInt int

func (d *decimalInt) String() string { return strconv.Itoa(int(*d)) }

func (d *decimalInt) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	*d = decimalInt(n)
	return nil
}
