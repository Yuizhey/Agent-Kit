// process-fixture stays alive until its owner closes stdin.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "supervise-worker" {
		child := exec.Command(os.Args[0], "worker")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "wait-for-listener" {
		conn, err := net.DialTimeout("tcp", os.Args[2], time.Second)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dependency is unavailable")
			os.Exit(1)
		}
		conn.Close()
		fmt.Println("dependency accepted connection")
		for {
			time.Sleep(time.Second)
		}
	}
	if len(os.Args) > 2 && os.Args[1] == "require-file" {
		// Give the panel time to capture the fixture identity before it exits.
		time.Sleep(650 * time.Millisecond)
		if _, err := os.Stat(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "required fixture file is missing")
			os.Exit(1)
		}
		for {
			time.Sleep(time.Second)
		}
	}
	if len(os.Args) > 1 && (os.Args[1] == "listener" || os.Args[1] == "delayed-listener") {
		address := "127.0.0.1:0"
		if os.Args[1] == "delayed-listener" && len(os.Args) > 2 {
			time.Sleep(1500 * time.Millisecond)
			address = os.Args[2]
		}
		listener, err := net.Listen("tcp4", address)
		if err != nil {
			panic(err)
		}
		defer listener.Close()
		fmt.Println(listener.Addr().(*net.TCPAddr).Port)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		fmt.Println("fixture started")
		for {
			time.Sleep(time.Second)
		}
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}
