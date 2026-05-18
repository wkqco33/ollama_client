package main

import (
	"os"

	"ollama_client/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
