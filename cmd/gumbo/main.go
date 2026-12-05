// Command gumbo is the CLI for Gumbo's shared machinery: hook guardrails, plugin
// packaging and run records.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Noladev/gumbo/internal/hook"
	"github.com/Noladev/gumbo/internal/pack"
	"github.com/Noladev/gumbo/internal/record"
)

const version = "0.0.1"

const usage = `gumbo: a software factory for small teams, on your subscriptions.

Usage:
  gumbo hook <guard> [--host claude-code|antigravity]   run a guardrail (reads the host's hook JSON on stdin)
  gumbo pack [--check] [--src plugin] [--out plugins/gumbo]   generate the plugin for every host
  gumbo record validate <file>...                     validate run records
  gumbo version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "hook":
		err = runHook(os.Args[2:], os.Stdin, os.Stdout)
	case "pack":
		err = runPack(os.Args[2:])
	case "record":
		err = runRecord(os.Args[2:])
	case "version", "--version":
		fmt.Println("gumbo", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", os.Args[1], usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gumbo:", err)
		os.Exit(1)
	}
}

// runHook never blocks a tool call because Gumbo itself failed: on any internal error it
// reports on stderr and exits 0 with no decision, so the host applies normal permissions.
func runHook(args []string, in io.Reader, out io.Writer) error {
	if len(args) < 1 {
		return fmt.Errorf("hook: name a guard (have: %v)", hook.Names())
	}
	name := args[0]
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	host := fs.String("host", "", "hook dialect: claude-code or antigravity (detected if omitted)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	guard, ok := hook.Lookup(name)
	if !ok {
		return fmt.Errorf("hook: unknown guard %q (have: %v)", name, hook.Names())
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return failOpen(err)
	}
	ev, err := hook.Parse(data, hook.Host(*host))
	if err != nil {
		return failOpen(err)
	}
	if err := hook.Respond(out, ev, guard.Check(ev)); err != nil {
		return failOpen(err)
	}
	return nil
}

func failOpen(err error) error {
	fmt.Fprintln(os.Stderr, "gumbo hook (no decision made):", err)
	return nil
}

func runPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	check := fs.Bool("check", false, "report drift instead of writing; exit 1 if generated files are stale")
	src := fs.String("src", "plugin", "plugin source directory")
	out := fs.String("out", "plugins/gumbo", "generated plugin directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := pack.Build(*src)
	if err != nil {
		return err
	}
	if *check {
		drift, err := pack.Check(*out, files)
		if err != nil {
			return err
		}
		if len(drift) > 0 {
			for _, d := range drift {
				fmt.Println(d)
			}
			return fmt.Errorf("%s is out of date with %s; run `gumbo pack`", *out, *src)
		}
		fmt.Printf("%s is up to date (%d files)\n", *out, len(files))
		return nil
	}
	if err := pack.Write(*out, files); err != nil {
		return err
	}
	fmt.Printf("wrote %d files to %s\n", len(files), *out)
	return nil
}

func runRecord(args []string) error {
	if len(args) < 2 || args[0] != "validate" {
		return fmt.Errorf("usage: gumbo record validate <file>...")
	}
	failed := 0
	for _, p := range args[1:] {
		data, err := os.ReadFile(p)
		if err == nil {
			_, err = record.Parse(data)
		}
		if err != nil {
			failed++
			fmt.Printf("FAIL %s: %v\n", p, err)
			continue
		}
		fmt.Printf("ok   %s\n", p)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d run records invalid", failed, len(args)-1)
	}
	return nil
}
