//go:build legacyinterop

package biz

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The optional rollback test runs the original Windows storage implementation
// from the local v1.8.7 object. It needs npm ci and full history, never a
// packaged legacy runtime, the installed app or an existing profile.
const legacyWindows = "feabb25a1bed8a4bb1d4bf23eb60b2d8697b8bdb"

func TestV1Interop(t *testing.T) {
	fixture := t.TempDir()
	base := filepath.Join(fixture, "profile")
	saveFixture(t, fixture, "package.json", map[string]string{"type": "module"})
	for _, name := range []string{"traffic/store.ts", "traffic/journal.ts", "storage/jsonFile.ts"} {
		git := exec.Command("git", "show", legacyWindows+":src/main/"+name)
		git.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
		source, err := git.Output()
		if err != nil {
			t.Fatal("v1.8.7 storage source is required in local Git history:", err)
		}
		if err = writeFileAtomic(filepath.Join(fixture, name), source); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(fixture, "fixture.ts")
	if err := os.WriteFile(script, []byte(legacyScript), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		c := exec.Command("node", append([]string{"--import", "tsx", script}, args...)...)
		b, e := c.CombinedOutput()
		if e != nil {
			t.Fatalf("v1: %s: %v", b, e)
		}
		t.Logf("%s", b)
	}
	run("write")
	current := migrateFixture(t, base)
	first, _, _, e := current.GetOrCreatePendingReport(time.Now())
	if e != nil || first == nil || first.Upload != 10 || first.Download != 20 {
		t.Fatal("v1 batch missing", e)
	}
	if e = current.MarkReported(first.ID, 10, 20, nil, time.Now()); e != nil {
		t.Fatal(e)
	}
	shared, _, _, e := current.GetOrCreatePendingReport(time.Now())
	if e != nil || shared == nil || shared.Upload != 15 || shared.Download != 16 {
		t.Fatal("v1 journal missing", e)
	}
	run("read", shared.ID, shared.ReportedAt)
}

const legacyScript = `
import {fileURLToPath} from 'node:url'
import assert from 'node:assert/strict'
import {TrafficStore} from './traffic/store'
const [, ,operation,id,time]=process.argv
const dir = fileURLToPath(new URL("./profile",import.meta.url))

const store=new TrafficStore(dir)
if(operation==='write'){
 await store.createDeviceSeed()
 await store.registerIdentity({userId:'local-1',deviceId:'local-2',name:'迁移测试'})
 await store.addTraffic(10,20)
 await store.flush()
 await store.getOrCreatePendingReport(10,20)
 await store.addTraffic(15,16,new Date(),{nodeName:'journal',durationMs:400})
 // Exit before flushing, just like an interrupted 1.x session.
}else{
 const before=await store.read()
 assert.deepEqual([before.totalUpload,before.totalDownload,before.pendingUpload,before.pendingDownload],[25,36,15,16])
 const report=await store.getOrCreatePendingReport(15,16)
 assert.deepEqual([report?.id,report?.reportedAt],[id,time])
 assert.equal(await store.markReported(15,16,new Date(),report!.id),true)
 await store.flush()
 const again=await new TrafficStore(dir).read()
 assert.deepEqual([again.totalUpload,again.totalDownload,again.pendingUpload,again.pendingDownload],[25,36,0,0])
 console.log('1.8.7 confirmed shared batch; reopen 25/36 and pending 0/0')
}
`
