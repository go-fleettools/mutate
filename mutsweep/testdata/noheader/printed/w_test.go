package w

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

var _, _, _ = fmt.Sprint, os.Exit, &sync.Mutex{}

func TestA(t *testing.T) {
	fmt.Println("panic: only words")
	t.Error("no")
}
