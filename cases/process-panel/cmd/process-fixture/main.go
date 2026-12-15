// process-fixture stays alive until its owner closes stdin.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "listener" {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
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
