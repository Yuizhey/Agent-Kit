package desktop

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"sync"
)

type Startup struct {
	mu   sync.Mutex
	name string
	args []string
	port int
}

func NewStartup(executable, dataDir string, port int) *Startup {
	id := sha256.Sum256([]byte(dataDir))
	return &Startup{
		name: fmt.Sprintf("io.github.yuizhey.process-panel.%x", id[:8]),
		args: []string{executable, "-data-dir", dataDir, "-port", strconv.Itoa(port)},
		port: port,
	}
}

func (s *Startup) Enabled() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled()
}

func (s *Startup) SetEnabled(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if enabled && s.port == 0 {
		return errors.New("use a fixed port to start Process Panel at sign-in")
	}
	return s.setEnabled(enabled)
}
