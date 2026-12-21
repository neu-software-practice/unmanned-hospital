package main

import (
	"database/sql"
	"log"
	"net"

	"github.com/cloudwego/kitex/server"
	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/record/handler"
)

func main() {
	cfg := config.Load("record")
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := recordservice.NewServer(handler.New(db), server.WithListener(ln))
	bootstrap.Probes(cfg.OpsAddr, addr)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
