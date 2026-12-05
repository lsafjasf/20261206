package main

import (
	"flag"
	"log"
	"net/http"

	"permsvc/internal/svc"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	data := flag.String("data", "data", "data directory for JSON checkpoints and snapshots")
	flag.Parse()

	service, err := svc.NewService(*data)
	if err != nil {
		log.Fatal(err)
	}
	// Seed default grants so a fresh service can run demos; every change is
	// appended to the persisted permission snapshot with its operator.
	for _, scope := range []svc.Scope{svc.ScopeFSRead, svc.ScopeFSWrite, svc.ScopeNetFetch} {
		if !service.Perms.Allowed(scope) {
			if _, err := service.Perms.Grant(scope, "bootstrap"); err != nil {
				log.Fatal(err)
			}
		}
	}
	// Local mock tool gateway. It re-verifies scope and lease on every
	// dispatch, so mocked responses can never bypass a revocation.
	service.Exec.Gate = &svc.MockGateway{
		Perms:     service.Perms,
		Leases:    service.Exec,
		Responses: map[string]string{},
	}
	log.Printf("permsvc listening on %s (data: %s)", *addr, *data)
	log.Fatal(http.ListenAndServe(*addr, service.Handler()))
}
