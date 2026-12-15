package control

import (
	"net"
	"strconv"
	"time"
)

func LoopbackReady(port uint16) bool {
	if port == 0 {
		return true
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))), 50*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
