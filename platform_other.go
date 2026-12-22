//go:build !windows

package main

import (
	"fmt"
	"os"
)

func fail(err error)                { fmt.Fprintln(os.Stderr, err) }
func single(string) (func(), error) { return func() {}, nil }
func openTarget(string) error       { return fmt.Errorf("only available on Windows") }
func window(url, _ string, quit <-chan struct{}) error {
	fmt.Println(url)
	<-quit
	return nil
}
