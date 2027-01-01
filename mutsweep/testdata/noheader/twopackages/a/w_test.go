package w

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

var _, _, _ = fmt.Sprint, os.Exit, &sync.Mutex{}

func TestA(t *testing.T) {}

func TestMain(m *testing.M) {
	m.Run()
	fmt.Println("fatal error: only words")
}
