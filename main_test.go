package main

import (
	"flag"
	"reflect"
	"testing"
)

func TestParseFlagsAcceptsFlagsOnEitherSide(t *testing.T) {
	run := func(args ...string) (positional []string, name string, interval int) {
		fs := flag.NewFlagSet("fly sub add", flag.ContinueOnError)
		nameFlag := fs.String("name", "", "")
		intervalFlag := fs.Int("interval", 24, "")
		if err := fs.Parse(nil); err != nil {
			t.Fatal(err)
		}
		return parseFlags(fs, args), *nameFlag, *intervalFlag
	}
	for _, args := range [][]string{
		{"https://example.org/sub", "--name", "Work", "--interval", "6"},
		{"--name", "Work", "--interval", "6", "https://example.org/sub"},
		{"--name=Work", "https://example.org/sub", "--interval=6"},
	} {
		positional, name, interval := run(args...)
		if !reflect.DeepEqual(positional, []string{"https://example.org/sub"}) || name != "Work" || interval != 6 {
			t.Fatalf("%v parsed as %v name=%q interval=%d", args, positional, name, interval)
		}
	}
	if positional, name, interval := run("https://example.org/sub"); len(positional) != 1 || name != "" || interval != 24 {
		t.Fatalf("defaults lost: %v %q %d", positional, name, interval)
	}
	if positional, _, _ := run("a", "b"); !reflect.DeepEqual(positional, []string{"a", "b"}) {
		t.Fatalf("several positional arguments: %v", positional)
	}
}
