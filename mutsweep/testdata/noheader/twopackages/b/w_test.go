package w

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

var _, _, _ = fmt.Sprint, os.Exit, &sync.Mutex{}

func TestB(t *testing.T) { t.Error("no") }
