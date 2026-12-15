package engine

import (
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestProcessInspectionRecordsOnlySelectedPIDAndDNSQuestion(t *testing.T) {
	var b Balancer
	b.recordProcessTCP(FlowPolicy{PID: 17, RuleID: "fixture-rule"}, "before.example", 443, "eth0")
	b.InspectProcess(17)
	b.recordProcessTCP(FlowPolicy{PID: 18, RuleID: "fixture-rule"}, "unselected.example", 443, "eth0")
	b.recordProcessTCP(FlowPolicy{PID: 17, RuleID: "fixture-rule"}, "visited.example", 443, "eth0")
	query := dnsmessage.Message{Questions: []dnsmessage.Question{{
		Name: dnsmessage.MustNewName("dns.example."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET,
	}}}
	payload, err := query.Pack()
	if err != nil {
		t.Fatal(err)
	}
	destination := &net.UDPAddr{IP: net.ParseIP("192.0.2.53"), Port: 53}
	b.recordProcessUDP(17, destination, "wlan0", "fixture-udp-rule", payload, false)
	b.recordProcessUDP(17, destination, "wlan0", "fixture-udp-rule", payload, false)
	seen := b.InspectProcess(17)
	if len(seen) != 2 || seen[0].Destination != "192.0.2.53:53" || seen[0].DNSQuestion != "dns.example. TypeA" ||
		seen[0].Adapter != "wlan0" || seen[0].RuleID != "fixture-udp-rule" ||
		seen[1].Destination != "visited.example:443" || seen[1].RuleID != "fixture-rule" {
		t.Fatalf("unexpected activity: %+v", seen)
	}
	destination.Port = 5353
	b.recordProcessUDP(17, destination, "wlan0", "fixture-udp-rule", payload, true)
	b.recordProcessTCP(FlowPolicy{PID: 17, RuleID: "fixture-rule", CustomDNS: "192.0.2.53:5353"}, "192.0.2.12", 53, "eth0")
	seen = b.InspectProcess(17)
	if len(seen) != 4 || !seen[0].DNS || !seen[1].DNS || seen[0].Destination != "192.0.2.53:5353" || seen[1].DNSQuestion != "dns.example. TypeA" {
		t.Fatalf("custom port DNS not observed: %+v", seen)
	}
	b.processInspection.expires = time.Now().Add(-time.Second)
	b.recordProcessTCP(FlowPolicy{PID: 17, RuleID: "fixture-rule"}, "after.example", 443, "eth0")
	if seen = b.InspectProcess(17); len(seen) != 0 {
		t.Fatalf("expired inspector retained activity: %+v", seen)
	}
}
