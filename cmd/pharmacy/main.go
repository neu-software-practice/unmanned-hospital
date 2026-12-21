package main

import (
	"log"
	"net"

	"github.com/cloudwego/kitex/server"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/handler"
)

func main() {
	cfg := config.Load("pharmacy")
	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := pharmacyservice.NewServer(&handler.Handler{}, server.WithListener(ln))
	bootstrap.Probes(cfg.OpsAddr, addr)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
