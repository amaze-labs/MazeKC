// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"
)

const (
	// DefaultRefresh is how often a repository's tags are read again.
	DefaultRefresh = 6 * time.Hour
	// retryAfterError: a repository whose last read failed is tried again
	// this much later (sooner than Refresh, later than a rate limit's reset).
	retryAfterError = 30 * time.Minute
	// forgetAfter: a repository no longer running anywhere is dropped from
	// the cache after this long.
	forgetAfter = 24 * time.Hour
	// tick is how often the wanted set is compared with the cache.
	tick = time.Minute
	// firstTick leaves the clusters' caches time to fill before the first round.
	firstTick = 20 * time.Second
	// parallel bounds the repositories read at once.
	parallel = 4
	// readTimeout bounds the whole read of one repository, every page and date.
	readTimeout = 2 * time.Minute
)

// Config is the part of the configuration the service uses.
type Config struct {
	Enabled bool
	Refresh time.Duration
	Mirrors []Mirror
}

// Want is one repository in use: the tags running, and the digests running
// under tags that are not release numbers (latest) or under no tag at all,
// which are dated by digest.
type Want struct {
	Ref     Ref // the repository (resolved through the mirrors); Tag and Digest unused
	Tags    []string
	Digests []string
	// Pulled: a node pulled a running pod's image straight from Ref.Host,
	// which is therefore a real registry and may be read on a private
	// address. Otherwise only a public address is dialled.
	Pulled bool
}

// Info is what is known of one repository. A published Info is never
// modified: an update replaces it.
type Info struct {
	Repo string
	// ReadAt is when the tags were last read in full, zero before the first read.
	ReadAt time.Time
	// Err is the last read's failure, said to the user; the dates of an
	// earlier read are kept alongside it.
	Err string
	// Tags are the repository's tags that read as release numbers.
	Tags []string
	// ByTag and ByDigest are the dates found, by tag and by digest. A key
	// with a zero Released was asked and has no date.
	ByTag    map[string]Dated
	ByDigest map[string]time.Time

	lastWanted time.Time
}

// Upgrades returns what the repository offers above the tag in use.
func (i *Info) Upgrades(inUse string) Upgrades { return upgradesFor(inUse, i.Tags) }

// Released returns when tag (or, for a tag that is not a release number or
// no tag, the digest running) came out, zero when not known.
func (i *Info) Released(tag, digest string) time.Time {
	if tag != "" && IsVersion(tag) {
		return i.ByTag[tag].Released
	}
	if digest != "" {
		if t, ok := i.ByDigest[digest]; ok && !t.IsZero() {
			return t
		}
		for _, d := range i.ByTag {
			if d.Digest == digest && !d.Released.IsZero() {
				return d.Released
			}
		}
	}
	if tag != "" {
		return i.ByTag[tag].Released
	}
	return time.Time{}
}

// Newest returns the date of the most recent release known, zero if none:
// what says whether a project is still maintained.
func (i *Info) Newest() time.Time {
	var newest time.Time
	for _, d := range i.ByTag {
		if d.Released.After(newest) {
			newest = d.Released
		}
	}
	for _, t := range i.ByDigest {
		if t.After(newest) {
			newest = t
		}
	}
	return newest
}

// Service keeps the registry information of the repositories in use.
type Service struct {
	cfg    Config
	log    *slog.Logger
	client *client
	now    func() time.Time

	mu    sync.RWMutex
	infos map[string]*Info
}

// New returns a service; Run starts its rounds.
func New(cfg Config, userAgent string, log *slog.Logger) *Service {
	if cfg.Refresh <= 0 {
		cfg.Refresh = DefaultRefresh
	}
	return &Service{cfg: cfg, log: log, client: newClient(userAgent), now: time.Now, infos: map[string]*Info{}}
}

// Enabled reports whether registries are read at all.
func (s *Service) Enabled() bool { return s != nil && s.cfg.Enabled }

// Refresh is the period of a repository's reads.
func (s *Service) Refresh() time.Duration { return s.cfg.Refresh }

// Mirrors are the configured mirrors, for Resolve.
func (s *Service) Mirrors() []Mirror {
	if s == nil {
		return nil
	}
	return s.cfg.Mirrors
}

// Info returns what is known of repo, nil before its first read.
func (s *Service) Info(repo string) *Info {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.infos[repo]
}

// Run reads the repositories inUse returns, at start and whenever one is
// due, until ctx ends. changed is called after each repository whose
// information changed.
func (s *Service) Run(ctx context.Context, inUse func() []Want, changed func()) {
	if !s.Enabled() {
		return
	}
	t := time.NewTimer(firstTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.Round(ctx, inUse(), changed)
		t.Reset(tick)
	}
}

// Round reads every repository of wants that is due, at most parallel at
// once, and forgets the repositories unused for forgetAfter.
func (s *Service) Round(ctx context.Context, wants []Want, changed func()) {
	now := s.now()
	type job struct {
		w    Want
		prev *Info
		full bool
	}
	var jobs []job
	s.mu.Lock()
	seen := map[string]bool{}
	for _, w := range wants {
		repo := w.Ref.Repo()
		seen[repo] = true
		prev := s.infos[repo]
		if prev != nil {
			// Marking use is bookkeeping, not news: no copy, no publish.
			prev.lastWanted = now
		}
		if full, due := s.due(w, prev, now); due {
			jobs = append(jobs, job{w, prev, full})
		}
	}
	for repo, info := range s.infos {
		if !seen[repo] && now.Sub(info.lastWanted) > forgetAfter {
			delete(s.infos, repo)
		}
	}
	s.mu.Unlock()

	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			info := s.read(ctx, j.w, j.prev, j.full)
			if info == nil {
				return
			}
			info.lastWanted = now
			s.mu.Lock()
			s.infos[info.Repo] = info
			s.mu.Unlock()
			if changed != nil {
				changed()
			}
		}()
	}
	wg.Wait()
}

// due says whether w needs a read, and whether a full one (tags again) or
// only the dates still missing.
func (s *Service) due(w Want, prev *Info, now time.Time) (full, due bool) {
	switch {
	case prev == nil || prev.ReadAt.IsZero():
		return true, true
	case prev.Err != "":
		return true, now.Sub(prev.ReadAt) > retryAfterError
	case now.Sub(prev.ReadAt) > s.cfg.Refresh:
		return true, true
	}
	return false, len(missing(w, prev)) > 0 || len(missingDigests(w, prev)) > 0
}

// needed is every tag of w's repository worth a date: the tags in use and
// what is above them; for a digest in use, the newest release to compare it
// with.
func needed(w Want, tags []string) []string {
	var out []string
	add := func(t string) {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	for _, t := range w.Tags {
		add(t)
		u := upgradesFor(t, tags)
		add(u.Newest)
		add(u.InLine)
		for _, r := range u.Recent {
			add(r)
		}
	}
	if len(w.Digests) > 0 {
		add(upgradesFor("", tags).Newest)
	}
	return out
}

func missing(w Want, i *Info) []string {
	var out []string
	for _, t := range needed(w, i.Tags) {
		if _, ok := i.ByTag[t]; !ok {
			out = append(out, t)
		}
	}
	return out
}

func missingDigests(w Want, i *Info) []string {
	var out []string
	for _, d := range w.Digests {
		if _, ok := i.ByDigest[d]; !ok {
			out = append(out, d)
		}
	}
	return out
}

// read reads w's repository: everything when full, else only the missing
// dates. It returns the new Info, or nil when the context ended.
func (s *Service) read(parent context.Context, w Want, prev *Info, full bool) *Info {
	ctx, cancel := context.WithTimeout(parent, readTimeout)
	defer cancel()
	if w.Pulled {
		ctx = trustHost(ctx, w.Ref.Host)
	}
	now := s.now()
	next := &Info{Repo: w.Ref.Repo(), ByTag: map[string]Dated{}, ByDigest: map[string]time.Time{}}
	if prev != nil {
		next.ReadAt, next.Err, next.Tags = prev.ReadAt, prev.Err, prev.Tags
		maps.Copy(next.ByTag, prev.ByTag)
		maps.Copy(next.ByDigest, prev.ByDigest)
	}
	var err error
	if w.Ref.Host == DockerHub {
		err = s.readHub(ctx, w, next, full)
	} else {
		err = s.readOCI(ctx, w, next, full)
	}
	if parent.Err() != nil {
		return nil
	}
	if full {
		next.ReadAt = now
		next.Err = ""
	}
	if err != nil {
		next.Err = err.Error()
		next.ReadAt = now
		s.log.Debug("registry read failed", "repo", next.Repo, "err", err.Error())
	}
	return next
}

// dating collects the dates of one read. A tag or digest that cannot be
// read keeps the date it had, if any, and does not stop the others unless
// its error concerns them too (aboutOneRef); the first error is the read's.
type dating struct {
	err  error
	stop bool
}

// keep notes err and reports whether the answer is to be kept: not found is
// an answer ("no date").
func (d *dating) keep(err error) bool {
	if err == nil || errors.Is(err, ErrNotFound) {
		return true
	}
	if d.err == nil {
		d.err = err
	}
	d.stop = !aboutOneRef(err)
	return false
}

// prune drops the dates of what w no longer needs.
func (i *Info) prune(w Want) {
	keep := needed(w, i.Tags)
	maps.DeleteFunc(i.ByTag, func(t string, _ Dated) bool { return !slices.Contains(keep, t) })
	maps.DeleteFunc(i.ByDigest, func(d string, _ time.Time) bool { return !slices.Contains(w.Digests, d) })
}

func (s *Service) readOCI(ctx context.Context, w Want, info *Info, full bool) error {
	sess := &session{host: w.Ref.Host, path: w.Ref.Path}
	if full {
		tags, err := s.client.ociTags(ctx, sess, w.Ref)
		if err != nil {
			return err
		}
		info.Tags = tags
		info.prune(w)
	}
	tags, digests := missing(w, info), missingDigests(w, info)
	if full {
		// Tags are re-dated on a full read: a tag can be pushed again.
		tags, digests = needed(w, info.Tags), w.Digests
	}
	var dates dating
	for _, t := range tags {
		if dates.stop {
			break
		}
		if d, err := s.client.ociDate(ctx, sess, w.Ref, t); dates.keep(err) {
			info.ByTag[t] = d
		}
	}
	for _, dg := range digests {
		if dates.stop {
			break
		}
		if d, err := s.client.ociDate(ctx, sess, w.Ref, dg); dates.keep(err) {
			info.ByDigest[dg] = d.Released
		}
	}
	return dates.err
}

func (s *Service) readHub(ctx context.Context, w Want, info *Info, full bool) error {
	// Digests are found only in the tag pages: a new one needs them read.
	if len(missingDigests(w, info)) > 0 {
		full = true
	}
	ask := missing(w, info)
	if full {
		tags, err := s.client.hubTags(ctx, w.Ref)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(tags))
		byTag := make(map[string]Dated, len(tags))
		byDigest := map[string]time.Time{}
		for _, t := range tags {
			names = append(names, t.Name)
			d := t.dated()
			byTag[t.Name] = d
			for _, dg := range append([]string{t.Digest}, imageDigests(t)...) {
				if dg != "" && d.Released.After(byDigest[dg]) {
					byDigest[dg] = d.Released
				}
			}
		}
		info.Tags = versionsOnly(names)
		// The tags in use are listed even when older than the pages read.
		for _, t := range w.Tags {
			if !slices.Contains(info.Tags, t) && IsVersion(t) {
				info.Tags = append(info.Tags, t)
			}
		}
		info.prune(w)
		// The pages hold hundreds of tags: only what is needed is taken, and
		// what they do not hold is asked by name.
		ask = nil
		for _, t := range needed(w, info.Tags) {
			if d, ok := byTag[t]; ok {
				info.ByTag[t] = d
			} else {
				ask = append(ask, t)
			}
		}
		for _, dg := range w.Digests {
			// A digest that is no longer any recent tag's has no date to give.
			info.ByDigest[dg] = byDigest[dg]
		}
	}
	var dates dating
	for _, t := range ask {
		if dates.stop {
			break
		}
		if ht, err := s.client.hubTag(ctx, w.Ref, t); dates.keep(err) {
			info.ByTag[t] = ht.dated()
		}
	}
	return dates.err
}

func imageDigests(t hubTag) []string {
	out := make([]string, 0, len(t.Images))
	for _, im := range t.Images {
		out = append(out, im.Digest)
	}
	return out
}

func versionsOnly(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if IsVersion(t) {
			out = append(out, t)
		}
	}
	return out
}
