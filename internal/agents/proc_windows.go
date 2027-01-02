package agents

import (
	"errors"
	"os/exec"
)

// Ticketer starts no agents on Windows yet.

func ownSession(*exec.Cmd) {}

func terminate(int) {}

func kill(int) {}

func processStart(int) (string, error) { return "", errors.New("can't be told on Windows") }
