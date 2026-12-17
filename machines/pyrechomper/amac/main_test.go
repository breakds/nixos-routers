package main

import (
	"testing"

	"github.com/miekg/dns"
)

func TestCandidate(t *testing.T) {
	const name = "s-amac.ataschool.cn."
	answer := func(lines ...string) *dns.Msg {
		msg := new(dns.Msg)
		for _, line := range lines {
			rr, err := dns.NewRR(line)
			if err != nil {
				t.Fatal(err)
			}
			msg.Answer = append(msg.Answer, rr)
		}
		return msg
	}
	const alias = name + " 300 IN CNAME edge.example."
	const first = "edge.example. 60 IN A 203.0.113.1"
	msg := answer(alias, first, "edge.example. 60 IN A 203.0.113.2")
	reply, ip := candidate(msg, name)
	if reply == nil || ip.String() != "203.0.113.1" || len(reply.Answer) != 2 || reply.Answer[0].String() != msg.Answer[0].String() {
		t.Fatalf("unexpected candidate %s for %v", ip, reply)
	}
	reply.Answer[0].Header().Ttl = 10
	if msg.Answer[0].Header().Ttl != 300 || len(msg.Answer) != 3 {
		t.Fatal("changed the fallback message")
	}

	signed := msg.Copy()
	signed.AuthenticatedData = true
	truncated := msg.Copy()
	truncated.Truncated = true
	negative := msg.Copy()
	negative.Rcode = dns.RcodeNameError
	for label, input := range map[string]*dns.Msg{
		"timeout": nil, "alias only": answer(alias), "missing alias": answer(first),
		"authenticated": signed, "truncated": truncated, "negative": negative,
		"signature":  {Answer: []dns.RR{msg.Answer[0], msg.Answer[1], &dns.RRSIG{Hdr: dns.RR_Header{Name: "edge.example.", Ttl: 60, Class: dns.ClassINET}}}},
		"expired":    answer(name + " 0 IN A 203.0.113.1"),
		"LAN":        answer(name + " 1 IN A 10.77.1.1"),
		"loopback":   answer(name + " 1 IN A 127.0.0.1"),
		"link-local": answer(name + " 1 IN A 169.254.1.1"),
		"shared":     answer(name + " 1 IN A 100.64.0.1"),
	} {
		if got, addr := candidate(input, name); got != nil || addr.IsValid() {
			t.Errorf("%s yielded %v", label, addr)
		}
	}
}
