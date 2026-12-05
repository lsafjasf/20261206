package httpapi

import (
	"net/http"

	"datasentinel/internal/auth"
	"datasentinel/internal/service"
)

// Server wires the service into the Go 1.24 ServeMux with method-based routes.
type Server struct {
	svc       *service.Service
	responder *responder
}

func NewServer(svc *service.Service) *Server {
	return &Server{
		svc:       svc,
		responder: &responder{registry: svc.Registry},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/v1/samples", s.require(auth.PermIngest, s.ingestSample))
	mux.HandleFunc("GET /api/v1/samples", s.require(auth.PermClusterRead, s.listSamples))
	mux.HandleFunc("GET /api/v1/samples/{id}", s.require(auth.PermClusterRead, s.getSample))

	mux.HandleFunc("POST /api/v1/samples/{id}/replace", s.require(auth.PermWithdraw, s.replaceCopy))

	mux.HandleFunc("GET /api/v1/clusters", s.require(auth.PermClusterRead, s.listClusters))
	mux.HandleFunc("GET /api/v1/clusters/{id}", s.require(auth.PermClusterRead, s.getCluster))
	mux.HandleFunc("POST /api/v1/clusters/{id}/withdraw", s.require(auth.PermWithdraw, s.withdrawCluster))

	mux.HandleFunc("POST /api/v1/mock/copies", s.require(auth.PermMockGenerate, s.generateMockCopy))
	mux.HandleFunc("GET /api/v1/mock/jobs", s.require(auth.PermMockGenerate, s.listMockJobs))

	mux.HandleFunc("GET /api/v1/benchmarks", s.require(auth.PermBenchmarkRead, s.listBenchmarks))
	mux.HandleFunc("GET /api/v1/notifications", s.require(auth.PermBenchmarkRead, s.listNotifications))

	mux.HandleFunc("GET /api/v1/models", s.require(auth.PermModelRead, s.listModels))
	mux.HandleFunc("POST /api/v1/models/release", s.require(auth.PermModelWrite, s.releaseModel))
	mux.HandleFunc("POST /api/v1/models/rollback", s.require(auth.PermModelWrite, s.rollbackModel))

	mux.HandleFunc("POST /api/v1/exports", s.require(auth.PermClusterRead, s.createExport))
	mux.HandleFunc("GET /api/v1/audit", s.require(auth.PermExportSensitive, s.auditLog))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}

// require resolves the X-Role header and enforces one permission.
func (s *Server) require(p auth.Permission, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role, err := auth.ParseRole(r.Header.Get("X-Role"))
		if err != nil {
			s.responder.fail(w, http.StatusUnauthorized, "", "unauthorized", err.Error())
			return
		}
		if !auth.Can(role, p) {
			s.responder.fail(w, http.StatusForbidden, role, "forbidden",
				"role "+string(role)+" lacks permission "+string(p))
			return
		}
		r = r.WithContext(withRole(r.Context(), role))
		h(w, r)
	}
}
