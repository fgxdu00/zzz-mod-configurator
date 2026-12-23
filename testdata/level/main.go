//go:build windows

// Level prints which rights a process has, for the test on Windows.
package main

import (
	"fmt"
	"os"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

func main() {
	pid, _ := strconv.Atoi(os.Args[1])
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		panic(err)
	}
	var t windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t); err != nil {
		panic(err)
	}
	var n uint32
	b := make([]byte, 256)
	if err := windows.GetTokenInformation(t, windows.TokenIntegrityLevel, &b[0], uint32(len(b)), &n); err != nil {
		panic(err)
	}
	fmt.Println((*windows.Tokenmandatorylabel)(unsafe.Pointer(&b[0])).Label.Sid)
}
