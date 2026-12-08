package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// aFilm serves bytes, and says how many it sent, honouring Range.
func aFilm(t *testing.T, data []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from := int64(0)
		if v := r.Header.Get("Range"); v != "" {
			if _, err := fmt.Sscanf(strings.TrimPrefix(v, "bytes="), "%d-", &from); err == nil && from > 0 {
				if from >= int64(len(data)) {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(data)))
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(data)-1, len(data)))
				w.Header().Set("Content-Length", strconv.Itoa(len(data)-int(from)))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(data[from:])
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestADownloadKeepsTheFileAndKnowsWhereItIs(t *testing.T) {
	data := []byte(strings.Repeat("film", 5000))
	srv := aFilm(t, data)
	dir := t.TempDir()
	d := newEmbyDownloads(dir, srv.Client())
	t.Cleanup(d.Close)
	_, added := d.Add(embyDownload{ID: "itm_1", Name: "隐剑鬼爪 (2004)", URL: srv.URL + "/film.mkv", Ext: ".mkv"})
	if !added {
		t.Fatal("the task was not taken")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := d.Has("itm_1"); ok && got.State == embyDownloadDone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, ok := d.Has("itm_1")
	if !ok || got.State != embyDownloadDone {
		t.Fatalf("the download is %+v", got)
	}
	path, ok := d.Local("itm_1")
	if !ok {
		t.Fatal("a finished download is not local")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(data) {
		t.Fatalf("the file is %d bytes, want %d", len(body), len(data))
	}
	if _, err := os.Stat(path + ".part"); err == nil {
		t.Fatal("the part file was left behind")
	}
	if got, ok := d.Has("itm_1"); ok && got.Done != int64(len(data)) {
		t.Fatalf("it says %d bytes are here", got.Done)
	}
}

func TestADownloadResumesFromThePartFile(t *testing.T) {
	data := []byte(strings.Repeat("x", 40000))
	srv := aFilm(t, data)
	dir := t.TempDir()
	d := newEmbyDownloads(dir, srv.Client())
	t.Cleanup(d.Close)
	task := embyDownload{ID: "itm_2", Name: "火旺", URL: srv.URL + "/a.mkv", Ext: ".mkv", Added: time.Now()}
	// A download cut short: half the file is in the part file, the list says
	// it is paused.
	path := d.pathOf(&task)
	os.WriteFile(path+".part", data[:20000], 0o644)
	d.tasks = append(d.tasks, &embyDownload{ID: "itm_2", Name: "火旺", URL: task.URL, Ext: ".mkv",
		State: embyDownloadPaused, Added: time.Now()})
	d.save()
	d.Resume("itm_2")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := d.Has("itm_2"); ok && got.State == embyDownloadDone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != len(data) || string(body) != string(data) {
		t.Fatalf("the resumed file is %d bytes, want %d", len(body), len(data))
	}
}

func TestADownloadThatFailsSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	d := newEmbyDownloads(t.TempDir(), srv.Client())
	t.Cleanup(d.Close)
	d.Add(embyDownload{ID: "itm_3", Name: "拔刺", URL: srv.URL + "/x.mkv"})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := d.Has("itm_3"); ok && got.State == embyDownloadFailed {
			if got.Err == "" {
				t.Fatal("it failed without saying why")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the download is %+v", mustTask(d, "itm_3"))
}

func mustTask(d *embyDownloads, id string) embyDownload {
	got, _ := d.Has(id)
	return got
}

func TestARemovedDownloadTakesItsFiles(t *testing.T) {
	data := []byte(strings.Repeat("y", 8000))
	srv := aFilm(t, data)
	d := newEmbyDownloads(t.TempDir(), srv.Client())
	t.Cleanup(d.Close)
	task, _ := d.Add(embyDownload{ID: "itm_4", Name: "疍家风云", URL: srv.URL + "/y.mkv"})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := d.Has("itm_4"); ok && got.State == embyDownloadDone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	path, ok := d.Local(task.ID)
	if !ok {
		t.Fatal("the download did not finish")
	}
	d.Remove(task.ID)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the file is still there")
	}
	if _, ok := d.Has("itm_4"); ok {
		t.Fatal("the task is still listed")
	}
}

func TestTheQueueSaysWhatItIsDoing(t *testing.T) {
	d := newEmbyDownloads(t.TempDir(), nil)
	t.Cleanup(d.Close)
	done, running, queued := d.Stats()
	if done+running+queued != 0 {
		t.Fatalf("an empty queue counts %d/%d/%d", done, running, queued)
	}
	line := embyDownloadsLine(0, 0, 0, 0)
	if line == "" {
		t.Fatal("an empty queue has no line")
	}
	if got := embyDownloadsLine(2, 1, 3, 1<<30); !strings.Contains(got, "2") || !strings.Contains(got, "1") {
		t.Fatalf("the line reads %q", got)
	}
}

func TestASafeNameSurvivesAFileSystem(t *testing.T) {
	cases := map[string]string{
		"隐剑鬼爪 (2004)":    "隐剑鬼爪 (2004)",
		"a/b:c*d?e":      "a_b_c_d_e",
		"  ..trimmed.. ": "trimmed",
		"":               "",
	}
	for in, want := range cases {
		if got := embySafeName(in); got != want {
			t.Fatalf("%q became %q, want %q", in, got, want)
		}
	}
	if got := embySafeName(strings.Repeat("长", 200)); len([]rune(got)) > 80 {
		t.Fatalf("a long name became %d runes", len([]rune(got)))
	}
	if filepath.Base(embySafeName("a/b")) != "a_b" {
		t.Fatal("a name kept its separator")
	}
}

func TestTheProgressBarKnowsWhatItDoesNotKnow(t *testing.T) {
	d := embyDownload{Total: 0}
	if p := d.progress(); p != -1 {
		t.Fatalf("a download of unknown size reads %v", p)
	}
	d = embyDownload{Total: 100, Done: 25}
	if p := d.progress(); p != 0.25 {
		t.Fatalf("a quarter reads %v", p)
	}
	d = embyDownload{Total: 100, Done: 200}
	if p := d.progress(); p != 1 {
		t.Fatalf("more than all reads %v", p)
	}
}
