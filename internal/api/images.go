// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/registry"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// imageUse is one container image running (or set to run) somewhere: the
// workload that owns it, as far as the caches tell, or the bare pod.
type imageUse struct {
	cluster   string
	ref       Ref // the workload, or the pod when it has none
	container string
	image     string       // as the spec writes it
	repo      registry.Ref // resolved through the mirrors
	via       string       // the mirror it came through, "" if none
	digest    string       // the digest running, or pinned in the spec
	// pulled: a pod's container status shows the image pulled from the
	// repository the spec names (registry.PulledFrom), so its host is a
	// real registry a node reached.
	pulled bool
}

func (u imageUse) tag() string { return u.repo.Tag }

// collectUses lists the images of c's cached workloads and pods. A pod's
// image counts under its topmost cached owner (Deployment, StatefulSet,
// DaemonSet, CronJob, Job), with the digest the pod runs; a workload with
// no pod (scaled to zero, a CronJob between runs) counts with its
// template's images. It never contacts the API server.
func collectUses(c *cluster.Cluster, mirrors []registry.Mirror) []imageUse {
	t := c.Triage()
	all := labels.Everything()
	var out []imageUse
	seen := map[string]int{}
	add := func(ref Ref, container, image, imageID string) {
		r, ok := registry.ParseRef(image)
		if !ok {
			return
		}
		pinned := r.Digest
		resolved, via := registry.Resolve(r, mirrors)
		digest := pinned
		if digest == "" {
			digest = registry.DigestOf(imageID)
		}
		key := ref.Kind + "/" + ref.Namespace + "/" + ref.Name + "/" + container + "/" + image
		pulled := registry.PulledFrom(r, imageID)
		if i, ok := seen[key]; ok {
			if out[i].digest == "" {
				out[i].digest = digest
			}
			out[i].pulled = out[i].pulled || pulled
			return
		}
		seen[key] = len(out)
		out = append(out, imageUse{cluster: c.Name(), ref: ref, container: container, image: image, repo: resolved, via: via,
			digest: digest, pulled: pulled})
	}
	addSpec := func(ref Ref, spec *corev1.PodSpec, st *corev1.PodStatus) {
		ids := map[string]string{}
		if st != nil {
			for _, cs := range append(slices.Clone(st.InitContainerStatuses), st.ContainerStatuses...) {
				ids[cs.Name] = cs.ImageID
			}
		}
		for _, ct := range append(slices.Clone(spec.InitContainers), spec.Containers...) {
			add(ref, ct.Name, ct.Image, ids[ct.Name])
		}
	}

	if pods, err := t.Pods().List(all); err == nil {
		for _, p := range pods {
			ref := cachedObject{gvrPods, "Pod", p, p}.ref()
			if chain := ownerChain(t, cachedObject{gvrPods, "Pod", p, p}); len(chain) > 0 {
				ref = chain[len(chain)-1]
			}
			addSpec(ref, &p.Spec, &p.Status)
		}
	}
	workload := func(o cachedObject, spec *corev1.PodSpec) { addSpec(o.ref(), spec, nil) }
	if l, err := t.Deployments().List(all); err == nil {
		for _, o := range l {
			workload(cachedObject{gvrDeployments, "Deployment", o, o}, &o.Spec.Template.Spec)
		}
	}
	if l, err := t.StatefulSets().List(all); err == nil {
		for _, o := range l {
			workload(cachedObject{gvrStatefulSets, "StatefulSet", o, o}, &o.Spec.Template.Spec)
		}
	}
	if l, err := t.DaemonSets().List(all); err == nil {
		for _, o := range l {
			workload(cachedObject{gvrDaemonSets, "DaemonSet", o, o}, &o.Spec.Template.Spec)
		}
	}
	if l, err := t.CronJobs().List(all); err == nil {
		for _, o := range l {
			workload(cachedObject{gvrCronJobs, "CronJob", o, o}, &o.Spec.JobTemplate.Spec.Template.Spec)
		}
	}
	if l, err := t.Jobs().List(all); err == nil {
		for _, o := range l {
			// A CronJob's Job counts under the CronJob, through its pods or its template.
			if or := controllerOf(o); or != nil && or.Kind == "CronJob" {
				continue
			}
			workload(cachedObject{gvrJobs, "Job", o, o}, &o.Spec.Template.Spec)
		}
	}
	return out
}

// ImageWants is what the registry service should know: every repository in
// use in any cluster, with its tags, the digests running under tags that
// are not release numbers, and whether a node pulled it from its host.
func ImageWants(m *cluster.Manager, reg *registry.Service) []registry.Want {
	byRepo := map[string]*registry.Want{}
	var order []string
	for _, c := range m.Clusters() {
		for _, u := range collectUses(c, reg.Mirrors()) {
			repo := u.repo.Repo()
			w := byRepo[repo]
			if w == nil {
				base := u.repo
				base.Tag, base.Digest = "", ""
				w = &registry.Want{Ref: base}
				byRepo[repo] = w
				order = append(order, repo)
			}
			if t := u.tag(); t != "" && !slices.Contains(w.Tags, t) {
				w.Tags = append(w.Tags, t)
			}
			if u.digest != "" && !registry.IsVersion(u.tag()) && !slices.Contains(w.Digests, u.digest) {
				w.Digests = append(w.Digests, u.digest)
			}
			// Pulled through a mirror says nothing of the upstream host.
			if u.pulled && u.via == "" {
				w.Pulled = true
			}
		}
	}
	out := make([]registry.Want, 0, len(order))
	for _, repo := range order {
		out = append(out, *byRepo[repo])
	}
	return out
}

// --- responses ---

// Release is a tag and when it came out ("" when not known).
type Release struct {
	Tag      string `json:"tag"`
	Released string `json:"released,omitempty"`
}

// ImageRow is one repository on the Images screen, over the clusters picked.
type ImageRow struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
	// Via is the mirror the images are pulled through, if any.
	Via string `json:"via,omitempty"`
	// Status is the age of the oldest release in use.
	Status status.Status `json:"status"`
	// InUse is the oldest release in use; OtherTags counts the other tags running.
	InUse     Release `json:"inUse"`
	OtherTags int     `json:"otherTags,omitempty"`
	// Newest is the newest release above InUse, InLine the newest with the
	// same major version when Newest is in another one.
	Newest   *Release `json:"newest,omitempty"`
	InLine   *Release `json:"inLine,omitempty"`
	UpToDate bool     `json:"upToDate"`
	// LastRelease is the most recent release known of the project;
	// Unmaintained says it is over a year old.
	LastRelease  string         `json:"lastRelease,omitempty"`
	Unmaintained bool           `json:"unmaintained"`
	Clusters     []string       `json:"clusters"`
	Workloads    int            `json:"workloads"`
	Kinds        map[string]int `json:"kinds"`
	// Error says why the registry could not be read; dates of an earlier
	// read may still be shown.
	Error  string `json:"error,omitempty"`
	ReadAt string `json:"readAt,omitempty"`

	released time.Time
}

// ImageSummary counts the rows by the age of their release in use.
type ImageSummary struct {
	Total        int `json:"total"`
	Bad          int `json:"bad"`
	Warn         int `json:"warn"`
	OK           int `json:"ok"`
	Unknown      int `json:"unknown"`
	Newer        int `json:"newer"`
	Unmaintained int `json:"unmaintained"`
}

// ImageCluster is a cluster as the filter shows it.
type ImageCluster struct {
	Name      string `json:"name"`
	Images    int    `json:"images"`
	Reachable bool   `json:"reachable"`
	Selected  bool   `json:"selected"`
	LastSeen  string `json:"lastSeen,omitempty"`
}

// Images is the answer of GET /api/images.
type Images struct {
	Lookups  bool           `json:"lookups"`
	Clusters []ImageCluster `json:"clusters"`
	Summary  ImageSummary   `json:"summary"`
	Images   []ImageRow     `json:"images"`
	// ReadAt is the oldest registry read among the rows: the data is at
	// least this fresh.
	ReadAt string `json:"readAt,omitempty"`
}

// ImageUseOut is one workload running the image.
type ImageUseOut struct {
	Cluster   string        `json:"cluster"`
	Ref       Ref           `json:"ref"`
	Container string        `json:"container"`
	Tag       string        `json:"tag"`
	Digest    string        `json:"digest,omitempty"`
	Released  string        `json:"released,omitempty"`
	Status    status.Status `json:"status"`

	released time.Time
}

// ImageRelease is a release on the detail's list.
type ImageRelease struct {
	Tag      string   `json:"tag"`
	Released string   `json:"released,omitempty"`
	InUse    []string `json:"inUse,omitempty"` // the clusters running it
	Newest   bool     `json:"newest,omitempty"`
	InLine   bool     `json:"inLine,omitempty"`

	released time.Time
}

// ImageDetail is the answer of GET /api/images/detail.
type ImageDetail struct {
	Image    ImageRow       `json:"image"`
	Uses     []ImageUseOut  `json:"uses"`
	Releases []ImageRelease `json:"releases"`
	// MoreReleases counts the releases above the one in use not listed.
	MoreReleases int    `json:"moreReleases,omitempty"`
	Lookups      bool   `json:"lookups"`
	NextCheck    string `json:"nextCheck,omitempty"`
}

// --- handlers ---

var repoRE = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]{1,5})?/[a-z0-9._-]+(/[a-z0-9._-]+)*$`)

// selectedClusters reads ?clusters=a,b: the clusters picked, all when
// absent. Names that are not configured are ignored (a filter remembered
// from an earlier configuration); a malformed one is a 400.
func (a *API) selectedClusters(w http.ResponseWriter, r *http.Request) (map[string]bool, bool) {
	raw, ok := r.URL.Query()["clusters"]
	sel := map[string]bool{}
	if !ok {
		for _, c := range a.m.Clusters() {
			sel[c.Name()] = true
		}
		return sel, true
	}
	for _, part := range strings.Split(strings.Join(raw, ","), ",") {
		if part == "" {
			continue
		}
		if !clusterNameRE.MatchString(part) {
			writeError(w, http.StatusBadRequest, "invalid cluster name")
			return nil, false
		}
		if _, known := a.m.Get(part); known {
			sel[part] = true
		}
	}
	return sel, true
}

// usesByCluster collects every cluster's uses, in configuration order.
func (a *API) usesByCluster() ([]*cluster.Cluster, [][]imageUse) {
	clusters := a.m.Clusters()
	mirrors := a.images.Mirrors()
	uses := perCluster(clusters, func(c *cluster.Cluster) []imageUse { return collectUses(c, mirrors) })
	return clusters, uses
}

// handleImages: GET /api/images[?clusters=a,b]. Every image running in the
// clusters picked, oldest release in use first, from the caches and the
// registry service's memory only.
func (a *API) handleImages(w http.ResponseWriter, r *http.Request) {
	sel, ok := a.selectedClusters(w, r)
	if !ok {
		return
	}
	now := a.now()
	clusters, uses := a.usesByCluster()
	out := Images{Lookups: a.images.Enabled(), Clusters: []ImageCluster{}, Images: []ImageRow{}}
	byRepo := map[string][]imageUse{}
	var order []string
	for i, c := range clusters {
		h := c.Health()
		repos := map[string]bool{}
		for _, u := range uses[i] {
			repos[u.repo.Repo()] = true
		}
		out.Clusters = append(out.Clusters, ImageCluster{Name: c.Name(), Images: len(repos), Reachable: h.Reachable,
			Selected: sel[c.Name()], LastSeen: rfc3339(h.LastSeen)})
		if !sel[c.Name()] {
			continue
		}
		for _, u := range uses[i] {
			repo := u.repo.Repo()
			if _, seen := byRepo[repo]; !seen {
				order = append(order, repo)
			}
			byRepo[repo] = append(byRepo[repo], u)
		}
	}
	var oldestRead time.Time
	for _, repo := range order {
		row, _ := a.imageRow(byRepo[repo], now)
		out.Images = append(out.Images, row)
		if info := a.images.Info(repo); info != nil && !info.ReadAt.IsZero() && (oldestRead.IsZero() || info.ReadAt.Before(oldestRead)) {
			oldestRead = info.ReadAt
		}
	}
	sortRows(out.Images)
	for _, row := range out.Images {
		out.Summary.Total++
		switch row.Status.State {
		case status.Bad:
			out.Summary.Bad++
		case status.Warn:
			out.Summary.Warn++
		case status.OK:
			out.Summary.OK++
		default:
			out.Summary.Unknown++
		}
		if row.Newest != nil {
			out.Summary.Newer++
		}
		if row.Unmaintained {
			out.Summary.Unmaintained++
		}
	}
	out.ReadAt = rfc3339(oldestRead)
	writeJSON(w, http.StatusOK, out)
}

// handleImageDetail: GET /api/images/detail?repo=…[&clusters=a,b].
func (a *API) handleImageDetail(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if len(repo) > 512 || !repoRE.MatchString(repo) {
		writeError(w, http.StatusBadRequest, "invalid repository")
		return
	}
	sel, ok := a.selectedClusters(w, r)
	if !ok {
		return
	}
	now := a.now()
	clusters, uses := a.usesByCluster()
	var mine []imageUse
	for i, c := range clusters {
		if !sel[c.Name()] {
			continue
		}
		for _, u := range uses[i] {
			if u.repo.Repo() == repo {
				mine = append(mine, u)
			}
		}
	}
	if len(mine) == 0 {
		writeError(w, http.StatusNotFound, "not running in the clusters picked")
		return
	}
	row, info := a.imageRow(mine, now)
	out := ImageDetail{Image: row, Uses: []ImageUseOut{}, Releases: []ImageRelease{}, Lookups: a.images.Enabled()}
	if info != nil && !info.ReadAt.IsZero() && a.images.Enabled() {
		out.NextCheck = rfc3339(info.ReadAt.Add(a.images.Refresh()))
	}

	inUseBy := map[string][]string{}
	for _, u := range mine {
		rel := releasedOf(info, u)
		out.Uses = append(out.Uses, ImageUseOut{Cluster: u.cluster, Ref: u.ref, Container: u.container, Tag: displayTag(u),
			Digest: u.digest, Released: rfc3339(rel), Status: status.ImageAge(rel, now), released: rel})
		if t := displayTag(u); !slices.Contains(inUseBy[t], u.cluster) {
			inUseBy[t] = append(inUseBy[t], u.cluster)
		}
	}
	sort.SliceStable(out.Uses, func(i, j int) bool { return olderFirst(out.Uses[i].released, out.Uses[j].released) })

	listed := map[string]*ImageRelease{}
	addRelease := func(tag string, rel time.Time) *ImageRelease {
		if tag == "" {
			return nil
		}
		if x, ok := listed[tag]; ok {
			return x
		}
		x := &ImageRelease{Tag: tag, Released: rfc3339(rel), InUse: inUseBy[tag], released: rel}
		listed[tag] = x
		return x
	}
	for _, u := range out.Uses {
		addRelease(u.Tag, u.released)
	}
	if info != nil {
		up := info.Upgrades(row.InUse.Tag)
		for _, t := range up.Recent {
			addRelease(t, info.ByTag[t].Released)
		}
		if x := addRelease(up.Newest, info.ByTag[up.Newest].Released); x != nil {
			x.Newest = true
		}
		if x := addRelease(up.InLine, info.ByTag[up.InLine].Released); x != nil {
			x.InLine = true
		}
		out.MoreReleases = max(up.Above-len(up.Recent), 0)
	}
	for _, x := range listed {
		out.Releases = append(out.Releases, *x)
	}
	sort.Slice(out.Releases, func(i, j int) bool {
		a, b := out.Releases[i], out.Releases[j]
		if !a.released.Equal(b.released) {
			return newerFirst(a.released, b.released)
		}
		return a.Tag > b.Tag
	})
	writeJSON(w, http.StatusOK, out)
}

// imageRow builds the row of one repository from its uses (all of the
// same repository), with the registry information it used.
func (a *API) imageRow(uses []imageUse, now time.Time) (ImageRow, *registry.Info) {
	first := uses[0]
	repo := first.repo.Repo()
	info := a.images.Info(repo)
	row := ImageRow{Repo: repo, Name: first.repo.Name(), Kinds: map[string]int{}}

	// The oldest release in use speaks for the row; without any date, the first use does.
	oldest := first
	var oldestAt time.Time
	tags := map[string]bool{}
	clusters := map[string]bool{}
	workloads := map[string]bool{}
	for _, u := range uses {
		tags[displayTag(u)] = true
		if !clusters[u.cluster] {
			clusters[u.cluster] = true
			row.Clusters = append(row.Clusters, u.cluster)
		}
		wk := u.cluster + "/" + u.ref.Kind + "/" + u.ref.Namespace + "/" + u.ref.Name
		if !workloads[wk] {
			workloads[wk] = true
			row.Kinds[u.ref.Kind]++
		}
		if u.via != "" {
			row.Via = u.via
		}
		if rel := releasedOf(info, u); !rel.IsZero() && (oldestAt.IsZero() || rel.Before(oldestAt)) {
			oldest, oldestAt = u, rel
		}
	}
	row.Workloads = len(workloads)
	row.OtherTags = len(tags) - 1
	row.InUse = Release{Tag: displayTag(oldest), Released: rfc3339(oldestAt)}
	row.Status = status.ImageAge(oldestAt, now)
	row.released = oldestAt

	switch {
	case !a.images.Enabled():
		row.Error = "Registry lookups are off"
		return row, nil
	case info == nil:
		row.Error = "Not read yet"
		return row, nil
	}
	row.Error = info.Err
	row.ReadAt = rfc3339(info.ReadAt)
	if info.ReadAt.IsZero() && info.Err == "" {
		row.Error = "Not read yet"
	}
	tag := oldest.tag()
	up := info.Upgrades(tag)
	if up.Newest != "" {
		row.Newest = &Release{Tag: up.Newest, Released: rfc3339(info.ByTag[up.Newest].Released)}
	}
	if up.InLine != "" {
		row.InLine = &Release{Tag: up.InLine, Released: rfc3339(info.ByTag[up.InLine].Released)}
	}
	if registry.IsVersion(tag) {
		row.UpToDate = up.Newest == "" && slices.Contains(info.Tags, tag) && info.Err == ""
	} else if tag != "" && oldest.digest != "" {
		// latest and the like: up to date while the tag still points at the digest running.
		d := info.ByTag[tag].Digest
		row.UpToDate = d != "" && d == oldest.digest
		if row.UpToDate {
			row.Newest = nil
		}
	} else if tag == "" && row.Newest != nil {
		// A digest alone: no tag says where it stands, so it is compared with
		// the newest release by digest, then by date.
		newest := info.ByTag[up.Newest]
		row.UpToDate = newest.Digest != "" && newest.Digest == oldest.digest
		if row.UpToDate || !releasedAfter(newest.Released, oldestAt) {
			row.Newest = nil
		}
	}
	last := info.Newest()
	row.LastRelease = rfc3339(last)
	row.Unmaintained = status.Unmaintained(last, now)
	return row, info
}

// releasedAfter reports whether release a came out after b, both known. The
// images of one release for different platforms are built minutes or hours
// apart: within a day they are the same release.
func releasedAfter(a, b time.Time) bool {
	return !a.IsZero() && !b.IsZero() && a.Sub(b) > 24*time.Hour
}

// releasedOf is when the release u runs came out, zero when not known.
func releasedOf(info *registry.Info, u imageUse) time.Time {
	if info == nil {
		return time.Time{}
	}
	return info.Released(u.tag(), u.digest)
}

// displayTag is the tag a use runs, or its short digest when it names none.
func displayTag(u imageUse) string {
	if t := u.tag(); t != "" {
		return t
	}
	if len(u.digest) > len("sha256:")+12 {
		return "@" + u.digest[len("sha256:"):len("sha256:")+12]
	}
	return "?"
}

// olderFirst orders release dates oldest first, unknown last.
func olderFirst(a, b time.Time) bool {
	switch {
	case a.IsZero():
		return false
	case b.IsZero():
		return true
	}
	return a.Before(b)
}

// newerFirst orders release dates newest first, unknown last.
func newerFirst(a, b time.Time) bool {
	switch {
	case a.IsZero():
		return false
	case b.IsZero():
		return true
	}
	return a.After(b)
}

// sortRows: oldest release in use first, the rows without a date last,
// then by name and repository.
func sortRows(rows []ImageRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.released.Equal(b.released) {
			return olderFirst(a.released, b.released)
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Repo < b.Repo
	})
}
