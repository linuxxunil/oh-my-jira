// devldap 是開發與測試用的假 AD，帳號全部是虛構的。絕不用於正式環境。
package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/linuxxunil/oh-my-jira/internal/auth/ldaptest"
)

func main() {
	if os.Getenv("OHJ_ENV") != "dev" {
		log.Fatal("devldap 只能在 OHJ_ENV=dev 執行")
	}
	addr := os.Getenv("DEVLDAP_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:13890"
	}
	srv, err := ldaptest.Start(addr, []ldaptest.User{
		{Login: "amy", Password: "amy-pass", DisplayName: "林小安", Email: "amy@example.test"},
		{Login: "bob", Password: "bob-pass", DisplayName: "王大明", Email: "bob@example.test"},
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("devldap 監聽 %s", addr)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	srv.Stop()
}
