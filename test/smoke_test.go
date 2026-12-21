//go:build integration

package test

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/transport"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
)

func TestTTHeader(t *testing.T) {
	t.Run("consult", func(t *testing.T) {
		c, err := consultservice.NewClient("consult", client.WithHostPorts("127.0.0.1:8881"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.GetLiveSession(context.Background(), &consult.GetLiveSessionReq{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 50001 {
			t.Fatalf("unexpected stub response: %v", resp)
		}
	})

	t.Run("pharmacy", func(t *testing.T) {
		c, err := pharmacyservice.NewClient("pharmacy", client.WithHostPorts("127.0.0.1:8882"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.QueryDrugSpecs(context.Background(), &pharmacy.QueryDrugSpecsReq{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 50001 {
			t.Fatalf("unexpected stub response: %v", resp)
		}
	})

	t.Run("billing", func(t *testing.T) {
		c, err := billingservice.NewClient("billing", client.WithHostPorts("127.0.0.1:8883"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.GetOrder(context.Background(), &billing.GetOrderReq{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 50001 {
			t.Fatalf("unexpected stub response: %v", resp)
		}
	})

	t.Run("record", func(t *testing.T) {
		c, err := recordservice.NewClient("record", client.WithHostPorts("127.0.0.1:8884"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.ListDoctors(context.Background(), &record.ListDoctorsReq{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 50001 {
			t.Fatalf("unexpected stub response: %v", resp)
		}
	})
}

func TestHTTP(t *testing.T) {
	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	client := http.Client{Timeout: 2 * time.Second}
	check := func(path string, status int) {
		t.Helper()
		resp, err := client.Get("http://127.0.0.1:" + path)
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s returned %s", path, resp.Status)
		}
	}
	for _, p := range []string{"6060", "6061", "6062", "6063", "6064"} {
		for _, path := range []string{"/livez", "/readyz", "/metrics"} {
			check(p+path, 200)
		}
	}
	check("9080/livez", 200)
	check(port+"/v1/unimplemented", 501)
	check("8090/unimplemented", 501)
}
