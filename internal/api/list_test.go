// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"strings"
	"testing"
)

type cappedList struct {
	Items []struct {
		Name   string     `json:"name"`
		Status jsonStatus `json:"status"`
		Cells  map[string]string
	} `json:"items"`
	Total     int   `json:"total"`
	Truncated *bool `json:"truncated"`
}

func (l cappedList) names() string {
	var out []string
	for _, it := range l.Items {
		out = append(out, it.Status.State+":"+it.Name)
	}
	return strings.Join(out, ",")
}

// I2: a list is capped after sorting worst first; bad and warn items are
// never cut, and the response says how many there were.
func TestListCappedWorstFirst(t *testing.T) {
	a, _ := fixture{}.start(t)
	defer func(n int) { maxListItems = n }(maxListItems)
	const path = "/api/clusters/homelab/r/core/v1/pods?namespace=photo-ml"

	var l cappedList
	get(t, a, path, 200, &l)
	if l.Total != 3 || l.Truncated != nil || len(l.Items) != 3 {
		t.Fatalf("uncapped = total %d, truncated %v, %d items", l.Total, l.Truncated, len(l.Items))
	}
	if got := l.names(); got != "bad:trainer-7d9f-abcde,warn:indexer-0,ok:web-0" {
		t.Fatalf("order = %s, want worst first", got)
	}

	maxListItems = 2
	l = cappedList{}
	get(t, a, path, 200, &l)
	if l.Total != 3 || l.Truncated == nil || !*l.Truncated || l.names() != "bad:trainer-7d9f-abcde,warn:indexer-0" {
		t.Fatalf("cap 2 = total %d, truncated %v, %s", l.Total, l.Truncated, l.names())
	}
	if l.Items[0].Cells["restarts"] != "14" {
		t.Fatalf("cells of a kept item = %v", l.Items[0].Cells)
	}

	// The cap never cuts what needs a look.
	maxListItems = 1
	l = cappedList{}
	get(t, a, path, 200, &l)
	if l.Total != 3 || l.Truncated == nil || l.names() != "bad:trainer-7d9f-abcde,warn:indexer-0" {
		t.Fatalf("cap 1 = total %d, truncated %v, %s", l.Total, l.Truncated, l.names())
	}

	// q finds what the cap left out; total counts the matches.
	l = cappedList{}
	get(t, a, path+"&q=WEB", 200, &l)
	if l.Total != 1 || l.Truncated != nil || l.names() != "ok:web-0" {
		t.Fatalf("q=web = total %d, truncated %v, %s", l.Total, l.Truncated, l.names())
	}
	// It also matches the hint and the cells, like the PWA's filter.
	l = cappedList{}
	get(t, a, path+"&q=RESTARTS", 200, &l)
	if l.Total != 1 || l.names() != "bad:trainer-7d9f-abcde" {
		t.Fatalf("q=restarts (a hint) = total %d, %s", l.Total, l.names())
	}
	get(t, a, path+"&q="+strings.Repeat("x", 254), 400, nil)
}
