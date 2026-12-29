package main

import (
	_ "embed"

	"github.com/nekorg/pawbar/cmd"
)

//go:embed docs/examples/pawbar.yaml
var example []byte

func main() {
	cmd.Pawbar(example)
}
