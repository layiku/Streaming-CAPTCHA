// Command nosh is a "no shell" stub.
// It is installed as /bin/sh in the server container image so that
// container shell-check gates can confirm the image has no real shell:
//
//	docker run --entrypoint /bin/sh image 2>&1 | grep -q "not found"
//
// nosh exits 127 and prints "not found" to stderr — the same exit code
// and message a POSIX shell emits when a command is not found.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "not found")
	os.Exit(127)
}
