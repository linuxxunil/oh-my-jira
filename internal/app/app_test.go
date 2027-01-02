package app

import (
	"testing"

	"github.com/linuxxunil/oh-my-jira/internal/config"
)

func TestAPIRefusesPrivateKey(t *testing.T) {
	a := &App{Cfg: config.Config{TokenPrivateKey: "x"}}
	if _, err := a.Handler(); err == nil {
		t.Fatal("API 持有私鑰時應拒絕啟動")
	}
}
