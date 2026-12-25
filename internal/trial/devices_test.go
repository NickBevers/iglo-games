package trial

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestSharedClients(t *testing.T) {
	r := Run{ClientID: 2, PairedIDs: []uint64{1, 2}, Profile: "/state/1/Iglo game session"}
	tv := `{"client_id":"1","app_state_folder":"1"}`
	phone := `{"client_id":"2","app_state_folder":"1"}`
	other := `{"client_id":"3","app_state_folder":"1"}`
	for _, list := range []string{tv, phone, tv + "," + tv, tv + "," + other, tv + "," + phone + "," + other, tv + `,{"client_id":"2","app_state_folder":"2"}`} {
		var clients clientList
		if err := json.Unmarshal([]byte(`{"success":true,"clients":[`+list+`]}`), &clients); err != nil {
			t.Fatal(err)
		}
		if r.paired(clients) {
			t.Errorf("accepted %s", list)
		}
	}
}

func TestPhoneReservation(t *testing.T) {
	const tv = `{"client_id":"1","app_state_folder":"1"}`
	const phone = `{"client_id":"12345","app_state_folder":"1"}`
	for name, clients := range map[string]string{
		"shared":         phone + "," + tv,
		"own folder":     tv + `,{"client_id":"12345","app_state_folder":"12345"}`,
		"unknown client": tv + "," + phone + `,{"client_id":"3","app_state_folder":"1"}`,
		"missing client": phone,
	} {
		t.Run(name, func(t *testing.T) {
			checkPhoneReservation(t, clients, name == "shared")
		})
	}
}

func checkPhoneReservation(t *testing.T, clients string, valid bool) {
	t.Helper()
	r := testRun(t)
	r.UID = uint32(os.Getuid())
	if r.UID == 0 {
		r.UID = 1000
	}
	r.Profile = filepath.Join(filepath.Dir(r.RunDir), "1", "Iglo game session")
	r.PairedIDs = []uint64{1, 12345}
	for _, dir := range []string{r.Profile, r.RunDir + "/wolf"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	l, err := NewManagedLease("phone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id, err := l.Prepare("phone", "request", "roms/gb/Example game.gb")
	if err != nil {
		t.Fatal(err)
	}
	r = l.run
	r.ContainerID = strings.Repeat("5", 64)
	w := Wolf{DockerSocket: r.RunDir + "/docker.sock", ContainerID: strings.Repeat("8", 64), ImageID: "sha256:" + strings.Repeat("9", 64)}
	var session atomic.Uint64
	var queried atomic.Bool
	wolf := func(resp http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/api/v1/clients":
			queried.Store(true)
			fmt.Fprintf(resp, `{"success":true,"clients":[%s]}`, clients)
		case "/api/v1/apps":
			fmt.Fprintf(resp, `{"success":true,"apps":[{"id":"42","title":"Iglo game session","runner":{"type":"docker","name":%q,"image":%q}}]}`, r.prefix(), esdeImage)
		case "/api/v1/sessions":
			if client := session.Load(); client != 0 {
				fmt.Fprintf(resp, `{"success":true,"sessions":[{"app_id":"42","client_id":"%d"}]}`, client)
			} else {
				fmt.Fprint(resp, `{"success":true,"sessions":[]}`)
			}
		default:
			t.Error("unexpected Wolf request")
		}
	}
	var started atomic.Bool
	unixServer(t, w.DockerSocket, func(resp http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/v1.45/containers/json":
			if session.Load() == 1 {
				fmt.Fprintf(resp, `[{"Id":%q,"Names":[%q]}]`, r.ContainerID, "/"+r.prefix()+"_12345")
			} else {
				fmt.Fprint(resp, "[]")
			}
		case "/v1.45/containers/" + w.ContainerID + "/start":
			unixServer(t, r.wolfSocket(), wolf)
			started.Store(true)
			resp.WriteHeader(204)
		case "/v1.45/containers/" + w.ContainerID + "/json":
			c := expectedDocker(r)
			c.ID, c.Image, c.Name = w.ContainerID, w.ImageID, "/iglo_wolf_"+filepath.Base(r.RunDir)
			c.HostConfig.RestartPolicy.Name = "no"
			c.Mounts = c.Mounts[:1]
			c.Mounts[0].Source, c.Mounts[0].Destination = r.RunDir+"/wolf", "/var/run/wolf"
			*c.Mounts[0].RW = true
			if !started.Load() {
				c.State.Status = "created"
				c.State.StartedAt = time.Time{}
				*c.State.Pid = 0
				*c.State.Running = false
			}
			json.NewEncoder(resp).Encode(c)
		default:
			t.Error("unexpected Docker request")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- w.Supervise(ctx, l) }()
	if !valid {
		if l.Ready(ctx, id) || <-result != runner.ErrHost || !queried.Load() || ctx.Err() != nil {
			t.Fatal("bad client list did not keep host offline")
		}
		return
	}
	if !l.Ready(ctx, id) {
		t.Fatal("shared host offline")
	}
	session.Store(12345)
	if n, ok := r.sessions(ctx, "42"); !ok || n != 1 || !r.matches(expectedDocker(r)) {
		t.Fatal("phone session or runner rejected")
	}
	session.Store(1)
	if err := <-result; err != runner.ErrHost || ctx.Err() != nil || l.Ready(ctx, id) {
		t.Fatal("TV session did not spend phone lease")
	}
	if _, err := l.Prepare("phone", "request", "roms/gb/Example game.gb"); err != runner.ErrBusy {
		t.Fatal("reused spent lease")
	}
}
