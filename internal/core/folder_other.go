//go:build !windows

package core

import (
	"errors"
	"os"
)

func DownloadsDir() (string, error) { return os.Getenv("MODPITA_DOWNLOADS"), nil }
func openURL(string) error          { return errors.New("この機能はWindowsで使えます") }
