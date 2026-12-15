// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import "log/slog"

// NewForTest returns a service that already knows infos and never reads a
// registry, for the tests of other packages.
func NewForTest(cfg Config, infos ...*Info) *Service {
	s := New(cfg, "mazekc-test", slog.New(slog.DiscardHandler))
	for _, i := range infos {
		s.infos[i.Repo] = i
	}
	return s
}
