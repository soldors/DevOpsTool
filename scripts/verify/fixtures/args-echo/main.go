// Command args-echo is a native argv-fidelity fixture. It echoes the exact
// argument vector it received as one JSON line on stdout, writes a fixed
// marker line on stderr, and exits with the code requested by
// "--exit-code N" (default 0). It is deliberately a native Windows process:
// PowerShell's own parser is not part of the contract under test.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

func main() {
	argv := os.Args[1:]
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	exitCode := 0
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] != "--exit-code" {
			continue
		}
		if n, convErr := strconv.Atoi(argv[i+1]); convErr == nil {
			exitCode = n
		}
	}
	payload, err := json.Marshal(struct {
		Argv []string `json:"argv"`
		Cwd  string   `json:"cwd"`
	}{Argv: argv, Cwd: cwd})
	if err != nil {
		fmt.Fprintln(os.Stderr, "args-echo: json: "+err.Error())
		os.Exit(90)
	}
	fmt.Fprintln(os.Stdout, "ARGS-ECHO "+string(payload))
	fmt.Fprintln(os.Stderr, "ARGS-ECHO-STDERR")
	os.Exit(exitCode)
}
