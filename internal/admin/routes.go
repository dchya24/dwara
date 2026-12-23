package admin

import "net/http"

// Register mounts the control-plane routes.
func (s *Server) Register(mux *http.ServeMux) {
	admin := func(pattern string, h handler) { mux.HandleFunc(pattern, s.wrap(true, h)) }
	user := func(pattern string, h handler) { mux.HandleFunc(pattern, s.wrap(false, h)) }

	mux.HandleFunc("POST /api/auth/login", s.login)
	user("POST /api/auth/logout", s.logout)
	user("GET /api/auth/me", s.me)
	user("POST /api/auth/password", s.password)

	admin("GET /api/users", s.listUsers)
	admin("POST /api/users", s.createUser)
	admin("PUT /api/users/{id}", s.updateUser)
	admin("DELETE /api/users/{id}", s.deleteUser)

	user("GET /api/keys", s.listKeys)
	user("POST /api/keys", s.createKey)
	user("PUT /api/keys/{id}", s.updateKey)
	user("DELETE /api/keys/{id}", s.deleteKey)
	user("GET /api/model-names", s.modelNames)

	admin("GET /api/providers", s.listProviders)
	admin("POST /api/providers", s.saveProvider)
	admin("PUT /api/providers/{id}", s.saveProvider)
	admin("DELETE /api/providers/{id}", s.deleteProvider)
	admin("POST /api/providers/{id}/test", s.testProvider)
	admin("POST /api/providers/{id}/sync-models", s.syncModels)
	admin("GET /api/providers/{id}/upstream-models", s.upstreamModels)

	admin("GET /api/connections", s.listConnections)
	admin("POST /api/connections", s.saveConnection)
	admin("PUT /api/connections/{id}", s.saveConnection)
	admin("DELETE /api/connections/{id}", s.deleteConnection)
	admin("POST /api/connections/{id}/test", s.testConnection)
	admin("POST /api/connections/{id}/reset-cooldown", s.resetCooldown)

	admin("GET /api/models", s.listModels)
	admin("POST /api/models", s.addModel)
	admin("POST /api/models/bulk", s.addModelsBulk)
	admin("POST /api/models/bulk-delete", s.deleteModelsBulk)
	admin("DELETE /api/models/{id}", s.deleteModel)

	admin("GET /api/aliases", s.listAliases)
	admin("POST /api/aliases", s.setAlias)
	admin("DELETE /api/aliases/{alias...}", s.deleteAlias)

	admin("GET /api/combos", s.listCombos)
	admin("POST /api/combos", s.saveCombo)
	admin("PUT /api/combos/{id}", s.saveCombo)
	admin("DELETE /api/combos/{id}", s.deleteCombo)

	user("GET /api/usage/summary", s.usageSummary)
	user("GET /api/usage/chart", s.usageChart)
	user("GET /api/usage/by-model", s.usageByModel)
	user("GET /api/usage/by-key", s.usageByKey)
	user("GET /api/usage/history", s.usageHistory)
	user("GET /api/usage/detail/{id}", s.usageDetail)

	admin("GET /api/pricing", s.listPrices)
	admin("POST /api/pricing", s.setPrice)
	admin("DELETE /api/pricing/{model...}", s.deletePrice)

	admin("GET /api/settings", s.getSettings)
	admin("PUT /api/settings", s.putSettings)
	admin("GET /api/logs/stream", s.logStream)
}
