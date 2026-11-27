package apicfg

import "slices"

// OmitLegacyExamples leaves unused starter records out of the workspace and
// future saves. Opening the workspace does not rewrite the configuration file.
func (s *Store) OmitLegacyExamples() {
	s.mu.Lock()
	defer s.mu.Unlock()

	const collectionID = "coll-demo"
	const requestID = "req-demo"
	const envID = "env-local"

	coll, ok := s.colls[collectionID]
	if ok && coll.Name == "演示集合" && coll.CreatedAt.Equal(coll.UpdatedAt) {
		req, exists := s.reqs[requestID]
		if exists && req.CollectionID == collectionID && req.Name == "回环健康检查" &&
			req.Method == MethodGet && req.URL == "{{base_url}}/health" &&
			req.AuthStyle == AuthNone && req.CredentialRef == "" && req.Body == "" && req.TimeoutSec == 0 &&
			req.CreatedAt.Equal(req.UpdatedAt) &&
			slices.Equal(req.Headers, []Header{{Key: "Accept", Value: "application/json"}}) {
			delete(s.reqs, requestID)
		}
		used := false
		for _, r := range s.reqs {
			if r.CollectionID == collectionID {
				used = true
				break
			}
		}
		if !used {
			delete(s.colls, collectionID)
		}
	}

	env, ok := s.envs[envID]
	if !ok || env.Name != "本机回环" || !env.CreatedAt.Equal(env.UpdatedAt) ||
		!slices.Equal(env.Variables, []Variable{{Key: "base_url", Value: "http://127.0.0.1:8080"}}) {
		return
	}
	for _, req := range s.reqs {
		if slices.Contains(MissingVars(req.URL, nil), "base_url") || slices.Contains(MissingVars(req.Body, nil), "base_url") {
			return
		}
		for _, h := range req.Headers {
			if slices.Contains(MissingVars(h.Value, nil), "base_url") {
				return
			}
		}
	}
	delete(s.envs, envID)
}
