package w

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

var _, _, _ = fmt.Sprint, os.Exit, &sync.Mutex{}

func TestA(t *testing.T) { t.Error("no") }

func TestMain(m *testing.M) {
	m.Run()
	panic("after")
}
