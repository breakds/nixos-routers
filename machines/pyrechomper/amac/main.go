// amac-dns is a loopback-only AdGuard upstream for two AMAC file hosts.
package main

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const unbound = "127.0.0.1:5335"

var paths = map[string]string{
	"s-amac.ataschool.cn.": "/client/js/player/assets/plugin/aliplayer-min.js",
	"o-file.ataschool.cn.": "/t0/favicon/e3/7e/d1/c6/eb/60/1a/8d/ba/a0/e37ed1c6eb601a8dbaa07157bff20e70.ico",
}

var providers = map[string]string{
	"8.8.8.8:853":         "dns.google",
	"1.1.1.1:853":         "cloudflare-dns.com",
	"149.112.112.112:853": "dns.quad9.net",
}

// Keep a complete alias chain and just the address we actually tested.
// Reject signed data, unexpected records, expired results and non-public IPs.
func candidate(msg *dns.Msg, name string) (*dns.Msg, netip.Addr) {
	if msg == nil || msg.Rcode != dns.RcodeSuccess || msg.AuthenticatedData || msg.Truncated {
		return nil, netip.Addr{}
	}
	reply := new(dns.Msg)
	var ip netip.Addr
	for _, rr := range msg.Answer {
		h := rr.Header()
		if h.Class != dns.ClassINET || !strings.EqualFold(h.Name, name) || h.Ttl == 0 {
			return nil, netip.Addr{}
		}
		switch r := rr.(type) {
		case *dns.CNAME:
			if ip.IsValid() {
				return nil, netip.Addr{}
			}
			name = r.Target
		case *dns.A:
			if ip.IsValid() {
				continue
			}
			addr, ok := netip.AddrFromSlice(r.A)
			addr = addr.Unmap()
			if !ok || !addr.Is4() || !addr.IsGlobalUnicast() || addr.IsPrivate() || shared.Contains(addr) || addr.As4()[0] == 0 {
				return nil, netip.Addr{}
			}
			ip = addr
		default:
			return nil, netip.Addr{}
		}
		reply.Answer = append(reply.Answer, dns.Copy(rr))
	}
	if !ip.IsValid() {
		return nil, netip.Addr{}
	}
	return reply, ip
}

var shared = netip.MustParsePrefix("100.64.0.0/10")

func download(ctx context.Context, name string, ip netip.Addr) bool {
	// Dial the candidate directly. The URL still controls Host and certificate checks.
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), "443"))
		},
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+strings.TrimSuffix(name, ".")+paths[name], nil)
	if err != nil {
		return false
	}
	res, err := tr.RoundTrip(req) // Never follow redirects.
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	const limit = 512 << 10
	n, err := io.Copy(io.Discard, io.LimitReader(res.Body, limit+1))
	return err == nil && n > 0 && n <= limit
}

func lookup(ctx context.Context, q *dns.Msg, addr, serverName string) *dns.Msg {
	c := dns.Client{Net: "tcp"}
	if serverName != "" {
		c.Net = "tcp-tls"
		c.TLSConfig = &tls.Config{ServerName: serverName}
	}
	r, _, err := c.ExchangeContext(ctx, q, addr)
	if err != nil || !r.Response || len(r.Question) != 1 || r.Question[0] != q.Question[0] {
		return nil
	}
	return r
}

// AdGuard caches completed answers. Only concurrent misses need sharing here.
var pending sync.Map

func selectAddress(name string) *dns.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	type result struct {
		normal bool
		msg    *dns.Msg
	}
	results := make(chan result, len(providers)+1)
	query := func(addr, server string) {
		q := new(dns.Msg).SetQuestion(name, dns.TypeA)
		q.SetEdns0(1232, true) // Request signatures so signed data stays with Unbound.
		results <- result{addr == unbound, lookup(ctx, q, addr, server)}
	}
	go query(unbound, "")
	for addr, server := range providers {
		go query(addr, server)
	}

	tested := make(map[netip.Addr]bool)
	checks := make(chan *dns.Msg, cap(results))
	var normal, winner *dns.Msg
	remaining := cap(results)
	active := 0
	for remaining+active > 0 {
		select {
		case <-ctx.Done():
			return normal
		case r := <-results:
			remaining--
			msg, ip := candidate(r.msg, name)
			if r.normal {
				normal = r.msg
				// Respect Unbound failures, negative answers and signed records.
				if msg == nil {
					return normal
				}
			}
			if msg != nil && !tested[ip] {
				tested[ip] = true
				active++
				go func() {
					if !download(ctx, name, ip) {
						msg = nil
					}
					checks <- msg
				}()
			}
		case msg := <-checks:
			active--
			if winner == nil {
				winner = msg
			}
		}
		if winner != nil && normal != nil {
			elapsed := uint32(time.Since(start)/time.Second) + 1
			for _, rr := range winner.Answer {
				h := rr.Header()
				if h.Ttl <= elapsed {
					return normal
				}
				h.Ttl = min(h.Ttl-elapsed, 60)
			}
			winner.RecursionAvailable = true
			winner.Response = true
			return winner
		}
	}
	return normal
}

func serve(w dns.ResponseWriter, q *dns.Msg) {
	var r *dns.Msg
	if len(q.Question) == 1 && q.Opcode == dns.OpcodeQuery {
		question := q.Question[0]
		name := strings.ToLower(question.Name)
		if paths[name] != "" && question.Qclass == dns.ClassINET && question.Qtype == dns.TypeA && !q.CheckingDisabled && q.RecursionDesired {
			run, loaded := pending.LoadOrStore(name, sync.OnceValue(func() *dns.Msg { return selectAddress(name) }))
			if !loaded {
				defer pending.Delete(name)
			}
			if answer := run.(func() *dns.Msg)(); answer != nil {
				r = answer.Copy()
				r.Id = q.Id
				r.Question = q.Question
				r.RecursionDesired = true
			}
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			r = lookup(ctx, q, unbound, "")
		}
	}
	if r == nil {
		r = new(dns.Msg).SetRcode(q, dns.RcodeServerFailure)
	}
	w.WriteMsg(r)
}

func main() {
	if socket := os.Getenv("NOTIFY_SOCKET"); socket != "" {
		c, err := net.Dial("unixgram", socket)
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			for range time.Tick(500 * time.Millisecond) {
				if _, err := c.Write([]byte("WATCHDOG=1")); err != nil {
					log.Fatal(err)
				}
			}
		}()
	}
	server := dns.Server{Addr: "127.0.0.1:5336", Net: "tcp", Handler: dns.HandlerFunc(serve)}
	log.Fatal(server.ListenAndServe())
}
