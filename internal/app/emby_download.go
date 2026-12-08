package app

// Downloads keep a film on this computer, so a line that goes down, or a
// server that does, costs nothing: the player opens the copy here. A download
// writes to a part file and takes its own name only when the last byte is in,
// and a download begun before resumes from where it stopped.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// embyDownloadState is where a download is.
type embyDownloadState uint8

const (
	embyDownloadQueued embyDownloadState = iota
	embyDownloadRunning
	embyDownloadDone
	embyDownloadFailed
	embyDownloadPaused
)

func (s embyDownloadState) label() string {
	switch s {
	case embyDownloadRunning:
		return "下载中"
	case embyDownloadDone:
		return "已下载"
	case embyDownloadFailed:
		return "失败"
	case embyDownloadPaused:
		return "已暂停"
	}
	return "等待中"
}

// embyDownload is one film being kept.
type embyDownload struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Series string `json:"series,omitempty"`
	Season int    `json:"season,omitempty"`
	Ep     int    `json:"episode,omitempty"`
	// Kind is "series" for an episode, "" for a film.
	Kind string `json:"kind,omitempty"`
	// Ext is the container the file keeps, ".mkv" for one that came that way.
	Ext string `json:"ext,omitempty"`
	URL string `json:"url"`
	// Total is how many bytes the server said, 0 when it did not say.
	Total int64 `json:"total,omitempty"`
	// Done is how many are here, of the part file too.
	Done  int64             `json:"done"`
	State embyDownloadState `json:"state"`
	Err   string            `json:"err,omitempty"`
	// Added is when it was asked for, Ended when it finished or failed.
	Added time.Time `json:"added"`
	Ended time.Time `json:"ended,omitempty"`

	cancel context.CancelFunc
}

// progress is how much of it is here, from 0 to 1, or -1 when the size is not
// known.
func (d *embyDownload) progress() float64 {
	if d.Total <= 0 {
		if d.State == embyDownloadDone {
			return 1
		}
		return -1
	}
	return min(1, float64(d.Done)/float64(d.Total))
}

// embyDownloads is every download, the queue, and the one running.
type embyDownloads struct {
	mu    sync.Mutex
	tasks []*embyDownload
	dir   string
	// client fetches, with no overall timeout: a film takes as long as it
	// takes.
	client *http.Client
	// headers are what the server asks for, taken at the start of each run.
	headers func() map[string]string
	// changed is closed and replaced whenever a task moves on, so a page that
	// watches it redraws without polling.
	changed chan struct{}
	running bool
	stop    chan struct{}
	stopped bool
}

// embyDownloadFile is what the list is kept in.
var embyDownloadFile = "emby-downloads.json"

func newEmbyDownloads(dir string, hc *http.Client) *embyDownloads {
	if hc == nil {
		hc = &http.Client{}
	}
	d := &embyDownloads{dir: dir, client: hc, changed: make(chan struct{}), stop: make(chan struct{})}
	d.load()
	return d
}

// watch is a channel closed when a task moves on.
func (d *embyDownloads) watch() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.changed
}

// notify wakes anything waiting on the queue: the channel is closed and
// replaced under the lock, so a watcher never reads a half-swapped one.
func (d *embyDownloads) notify() {
	d.mu.Lock()
	if d.changed != nil {
		close(d.changed)
	}
	d.changed = make(chan struct{})
	d.mu.Unlock()
}

// list is a copy of the tasks, newest first.
func (d *embyDownloads) list() []embyDownload {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]embyDownload, 0, len(d.tasks))
	for _, t := range d.tasks {
		out = append(out, *t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out
}

func (d *embyDownloads) get(id string) (*embyDownload, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.tasks {
		if t.ID == id {
			return t, true
		}
	}
	return nil, false
}

// Local is where a film that is here is, and whether it is here whole.
func (d *embyDownloads) Local(id string) (string, bool) {
	t, ok := d.get(id)
	if !ok || t.State != embyDownloadDone {
		return "", false
	}
	path := d.pathOf(t)
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		return "", false
	}
	return path, true
}

// Has reports whether a film is queued, running or kept.
func (d *embyDownloads) Has(id string) (embyDownload, bool) {
	t, ok := d.get(id)
	if !ok {
		return embyDownload{}, false
	}
	return *t, true
}

// pathOf is where a task's file goes.
func (d *embyDownloads) pathOf(t *embyDownload) string {
	ext := t.Ext
	if ext == "" {
		ext = ".mkv"
	}
	name := embySafeName(t.Name)
	if name == "" {
		name = "film"
	}
	// The id keeps two films of one name apart, and keeps a renamed file
	// findable after the list is lost.
	return filepath.Join(d.dir, name+"-"+embySafeName(t.ID)+ext)
}

// embySafeName keeps a name a file system takes.
var embyBadName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func embySafeName(s string) string {
	s = embyBadName.ReplaceAllString(strings.TrimSpace(s), "_")
	s = strings.Trim(s, " .")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

// Add queues a film to keep, or returns the task it already has.
func (d *embyDownloads) Add(t embyDownload) (embyDownload, bool) {
	if t.ID == "" || t.URL == "" {
		return embyDownload{}, false
	}
	d.mu.Lock()
	for _, have := range d.tasks {
		if have.ID == t.ID {
			// A failed or paused one is asked for again; a done one is kept.
			if have.State == embyDownloadFailed || have.State == embyDownloadPaused {
				have.State = embyDownloadQueued
				have.Err = ""
				have.URL = t.URL
			}
			out := *have
			d.mu.Unlock()
			d.save()
			d.kick()
			return out, true
		}
	}
	if t.Added.IsZero() {
		t.Added = time.Now()
	}
	t.State = embyDownloadQueued
	cp := t
	d.tasks = append(d.tasks, &cp)
	d.mu.Unlock()
	d.save()
	d.kick()
	return cp, true
}

// Pause stops a download where it is, keeping the part file.
func (d *embyDownloads) Pause(id string) {
	d.mu.Lock()
	for _, t := range d.tasks {
		if t.ID != id {
			continue
		}
		if t.State == embyDownloadRunning || t.State == embyDownloadQueued {
			if t.cancel != nil {
				t.cancel()
			}
			t.State = embyDownloadPaused
		}
	}
	d.mu.Unlock()
	d.save()
	d.notify()
}

// Resume asks a paused download to go on.
func (d *embyDownloads) Resume(id string) {
	d.mu.Lock()
	for _, t := range d.tasks {
		if t.ID == id && t.State == embyDownloadPaused {
			t.State = embyDownloadQueued
			t.Err = ""
		}
	}
	d.mu.Unlock()
	d.save()
	d.kick()
}

// Remove deletes a download and its files.
func (d *embyDownloads) Remove(id string) {
	d.mu.Lock()
	for i, t := range d.tasks {
		if t.ID != id {
			continue
		}
		if t.cancel != nil {
			t.cancel()
		}
		path := d.pathOf(t)
		d.tasks = append(d.tasks[:i], d.tasks[i+1:]...)
		d.mu.Unlock()
		os.Remove(path)
		os.Remove(path + ".part")
		d.save()
		d.notify()
		return
	}
	d.mu.Unlock()
}

// kick starts the worker once, when something is queued.
func (d *embyDownloads) kick() {
	d.mu.Lock()
	if d.running || d.stopped {
		d.mu.Unlock()
		return
	}
	d.running = true
	d.mu.Unlock()
	go d.run()
}

// Close stops the worker and every download under way.
func (d *embyDownloads) Close() {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	d.stopped = true
	for _, t := range d.tasks {
		if t.cancel != nil {
			t.cancel()
		}
		if t.State == embyDownloadRunning || t.State == embyDownloadQueued {
			t.State = embyDownloadPaused
		}
	}
	close(d.stop)
	d.mu.Unlock()
	d.save()
}

// run takes tasks one at a time, in the order they were asked for.
func (d *embyDownloads) run() {
	for {
		select {
		case <-d.stop:
			d.mu.Lock()
			d.running = false
			d.mu.Unlock()
			return
		default:
		}
		t := d.next()
		if t == nil {
			d.mu.Lock()
			d.running = false
			// A task queued between the look and the flag would otherwise
			// wait for the next Add: the check and the flag are one step.
			again := false
			for _, q := range d.tasks {
				if q.State == embyDownloadQueued {
					again = true
					break
				}
			}
			if again {
				d.running = true
			}
			d.mu.Unlock()
			if again {
				continue
			}
			return
		}
		d.fetch(t)
	}
}

// next takes the oldest queued task and marks it running.
func (d *embyDownloads) next() *embyDownload {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.tasks {
		if t.State == embyDownloadQueued {
			t.State = embyDownloadRunning
			t.Err = ""
			t.Added = time.Now()
			return t
		}
	}
	return nil
}

// fetch writes one task's film, resuming from the part file it finds.
func (d *embyDownloads) fetch(t *embyDownload) {
	path := d.pathOf(t)
	part := path + ".part"
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		d.fail(t, err)
		return
	}
	var have int64
	if fi, err := os.Stat(part); err == nil {
		have = fi.Size()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	if t.cancel != nil {
		t.cancel()
	}
	t.cancel = cancel
	d.mu.Unlock()
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		d.fail(t, err)
		return
	}
	if d.headers != nil {
		for k, v := range d.headers() {
			req.Header.Set(k, v)
		}
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := d.client.Do(req)
	if err != nil {
		d.fail(t, err)
		return
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		if have > 0 { // the server sent the whole file: start over
			have = 0
			os.Remove(part)
		}
	case http.StatusPartialContent:
		// as asked
	case http.StatusRequestedRangeNotSatisfiable:
		// The part file is at least as long as the film: finish it.
		d.finish(t, part, path, have)
		return
	default:
		d.fail(t, fmt.Errorf("服务器返回 %s", resp.Status))
		return
	}
	total := resp.ContentLength
	if resp.StatusCode == http.StatusPartialContent {
		if skip, ok := contentRangeStart(resp.Header.Get("Content-Range")); ok && skip != have {
			// The server resumed somewhere else than asked; take it as it is.
			have = skip
		}
		if n := resp.ContentLength; n >= 0 {
			total = have + n
		}
	}
	d.mu.Lock()
	t.Total, t.Done = total, have
	d.mu.Unlock()
	d.notify()

	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		d.fail(t, err)
		return
	}
	buf := make([]byte, 256<<10)
	var written int64 = have
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				d.fail(t, werr)
				return
			}
			written += int64(n)
			d.mu.Lock()
			t.Done = written
			d.mu.Unlock()
			if time.Since(last) > 250*time.Millisecond {
				last = time.Now()
				d.save()
				d.notify()
			}
		}
		if rerr != nil {
			f.Close()
			if errors.Is(rerr, io.EOF) {
				d.finish(t, part, path, written)
				return
			}
			if ctx.Err() != nil {
				d.pauseQuietly(t, written)
				return
			}
			d.fail(t, rerr)
			return
		}
	}
}

// contentRangeStart reads where a partial answer begins, "bytes 100-999/1000".
func contentRangeStart(v string) (int64, bool) {
	if !strings.HasPrefix(v, "bytes ") {
		return 0, false
	}
	rest := strings.TrimPrefix(v, "bytes ")
	dash := strings.IndexByte(rest, '-')
	if dash <= 0 {
		return 0, false
	}
	var n int64
	_, err := fmt.Sscanf(rest[:dash], "%d", &n)
	return n, err == nil
}

// finish renames the part file into place.
func (d *embyDownloads) finish(t *embyDownload, part, path string, size int64) {
	if err := os.Rename(part, path); err != nil {
		d.fail(t, err)
		return
	}
	d.mu.Lock()
	t.State = embyDownloadDone
	t.Done, t.Total = size, max(size, t.Total)
	t.Err = ""
	t.Ended = time.Now()
	d.mu.Unlock()
	d.save()
	d.notify()
	log.Printf("emby: downloaded %s to %s", t.Name, path)
}

// pauseQuietly keeps what arrived when the viewer stopped it.
func (d *embyDownloads) pauseQuietly(t *embyDownload, size int64) {
	d.mu.Lock()
	if t.State != embyDownloadPaused {
		t.State = embyDownloadPaused
	}
	t.Done = size
	d.mu.Unlock()
	d.save()
	d.notify()
}

func (d *embyDownloads) fail(t *embyDownload, err error) {
	d.mu.Lock()
	t.State = embyDownloadFailed
	t.Err = err.Error()
	t.Ended = time.Now()
	d.mu.Unlock()
	d.save()
	d.notify()
	log.Printf("emby: download of %s failed: %v", t.Name, err)
}

// save writes the list, without the part files' sizes which are read back from
// the disk when a download resumes.
func (d *embyDownloads) save() {
	if d.dir == "" {
		return
	}
	d.mu.Lock()
	data := struct {
		Tasks []embyDownload `json:"tasks"`
	}{}
	for _, t := range d.tasks {
		cp := *t
		cp.cancel = nil
		data.Tasks = append(data.Tasks, cp)
	}
	d.mu.Unlock()
	blob, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	path := filepath.Join(d.dir, embyDownloadFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o644); err != nil {
		return
	}
	os.Rename(tmp, path)
}

// load reads the list back, taking each part file's size as what is here.
func (d *embyDownloads) load() {
	if d.dir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(d.dir, embyDownloadFile))
	if err != nil {
		return
	}
	var list struct {
		Tasks []embyDownload `json:"tasks"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return
	}
	for i := range list.Tasks {
		t := list.Tasks[i]
		t.cancel = nil
		path := d.pathOf(&t)
		if t.State == embyDownloadRunning || t.State == embyDownloadQueued {
			// It was cut short by the program closing: it waits to resume.
			t.State = embyDownloadPaused
		}
		if t.State == embyDownloadDone {
			if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
				t.State = embyDownloadFailed
				t.Err = "文件不在了"
			} else {
				t.Done, t.Total = fi.Size(), max(t.Total, fi.Size())
			}
		}
		if t.State == embyDownloadPaused {
			if fi, err := os.Stat(path + ".part"); err == nil {
				t.Done = fi.Size()
			}
		}
		cp := t
		d.tasks = append(d.tasks, &cp)
	}
}

// Stats counts what is kept, running and waiting, for the dock's mark.
func (d *embyDownloads) Stats() (done, running, queued int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.tasks {
		switch t.State {
		case embyDownloadDone:
			done++
		case embyDownloadRunning:
			running++
		case embyDownloadQueued:
			queued++
		}
	}
	return
}
