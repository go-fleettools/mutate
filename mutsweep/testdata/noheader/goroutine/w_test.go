package w

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

var _, _, _ = fmt.Sprint, os.Exit, &sync.Mutex{}

func TestA(t *testing.T) {}

func TestB(t *testing.T) {
	go func() { panic("x") }()
	select {}
}
