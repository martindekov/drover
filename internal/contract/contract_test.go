package contract

import (
	"strings"
	"testing"
)

func TestSplitCRLF(t *testing.T) {
	front, body, err := Split(strings.NewReader("---\r\ndrover: v1\r\n---\r\nhello\r\n"))
	if err != nil || string(front) != "drover: v1" || body != "hello\n" {
		t.Fatalf("front=%q body=%q err=%v", front, body, err)
	}
}
