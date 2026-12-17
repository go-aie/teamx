package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
	"golang.org/x/term"
)

var errDenied = errors.New("配对码无效、已使用、申请被拒绝或已超时。请在设置中重新添加设备")

func pairCall(ctx context.Context, c *link.Connector, q link.PairRequest, key string) (link.PairResult, error) {
	var result link.PairResult
	body, err := json.Marshal(q)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Origin+link.Prefix+"pair", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := c.Client.Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	if res.StatusCode == 403 {
		return result, errDenied
	}
	if res.StatusCode != 200 {
		return result, fmt.Errorf("Worker pairing HTTP %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result) != nil || result.ID == "" || !result.Scope.Valid() || !result.Scope.Execution || q.ID != "" && q.ID != result.ID {
		return result, link.ErrProtocol
	}
	return result, nil
}

type pendingPair struct {
	Identity identity
	ID       string
}

func promptPair(ctx context.Context, c *link.Connector, id identity) (pendingPair, string, error) {
	var err error
	in := bufio.NewReader(os.Stdin)
	fmt.Printf("服务 %s\n请输入「设置 → 协作」中的配对码：", c.Origin)
	var code string
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, e := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if e != nil {
			return pendingPair{}, "", e
		}
		code = string(b)
	} else {
		code, err = in.ReadString('\n')
		if err != nil {
			return pendingPair{}, "", err
		}
	}
	code = strings.TrimSpace(code)
	preview, e := pairCall(ctx, c, link.PairRequest{Action: "preview", Code: code}, "")
	if e != nil {
		return pendingPair{}, "", e
	}
	id.Scope = preview.Scope
	h := c.Hello
	fmt.Printf("账号 %q  Space %q\n", id.Scope.Account, id.Scope.Space)
	if id.Scope.PerCollaboration {
		fmt.Println("每次开始协作时，由用户选择此设备并授权本次仓库。")
	} else {
		fmt.Printf("仅限仓库 %q\n", id.Scope.Repository)
	}
	fmt.Printf("设备授权有效期 24 小时。派工后远程 Codex 可接收源码、任务文本并调用模型和协作工具。\n设备 %q %s/%s 并发 %d\n指纹 %s\n确认提交申请？[y/N] ", h.Host, h.OS, h.Arch, h.MaxWorkers, link.Fingerprint(id.Key))
	answer, e := in.ReadString('\n')
	if e != nil || !strings.EqualFold(strings.TrimSpace(answer), "y") {
		if _, err := pairCall(ctx, c, link.PairRequest{Action: "cancel", Code: code, ID: preview.ID}, ""); err != nil {
			return pendingPair{}, "", errors.New("未提交申请。请在网页核对并取消配对码。")
		}
		return pendingPair{}, "", errors.New("已取消，未提交申请")
	}
	return pendingPair{id, preview.ID}, code, nil
}

func pairDevice(ctx context.Context, c *link.Connector, id identity, pending string, writer *persistence.Writer) (identity, error) {
	var p pendingPair
	err := persistence.ReadJSON(pending, &p, 4096)
	if errors.Is(err, os.ErrNotExist) {
		var code string
		p, code, err = promptPair(ctx, c, id)
		if err != nil {
			return id, err
		}
		h := c.Hello
		h.Scope = p.Identity.Scope
		if err = writer.Save(pending, p, 4096); err != nil {
			return id, err
		}
		_, err = pairCall(ctx, c, link.PairRequest{Action: "submit", Code: code, ID: p.ID, Hello: h}, id.Key)
		// If the submit response was lost, query the original request below.
		if errors.Is(err, errDenied) {
			_ = os.Remove(pending)
			return id, err
		}
	} else if err != nil {
		return id, err
	} else if p.Identity.Origin != c.Origin || p.ID == "" || len(p.Identity.Key) < 26 {
		return id, link.ErrProtocol
	}
	id = p.Identity
	fmt.Println("请在网页核对指纹并确认。")
	for {
		result, e := pairCall(ctx, c, link.PairRequest{Action: "status", ID: p.ID}, id.Key)
		if e != nil {
			if errors.Is(e, errDenied) {
				_ = os.Remove(pending)
			}
			return id, e
		}
		if result.Scope != id.Scope {
			return id, link.ErrProtocol
		}
		if result.Approved {
			return id, nil
		}
		select {
		case <-ctx.Done():
			return id, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func deviceIdentity(ctx context.Context, c *link.Connector, dir string, interactive bool) (identity, error) {
	path := filepath.Join(dir, "device.json")
	var id identity
	if err := persistence.ReadJSON(path, &id, 4096); err == nil {
		if id.Origin != c.Origin || len(id.Key) < 26 || !id.Scope.Valid() || interactive && !id.Scope.Execution || !interactive && id.Scope != c.Hello.Scope {
			return id, errors.New("device bound to another origin or scope, use a fresh private directory")
		}
		return id, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return id, err
	}
	id = identity{c.Origin, rand.Text(), c.Hello.Scope}
	writer := persistence.NewWriter(persistence.DefaultOperations())
	if interactive {
		pending := filepath.Join(dir, "pairing.json")
		approved, err := pairDevice(ctx, c, id, pending, writer)
		if err != nil {
			return id, err
		}
		// The execution slot is locked for the entire pairing. Keep the pending
		// credential recoverable until the final identity is durably installed.
		if err = writer.Save(path, approved, 4096); err == nil {
			_ = os.Remove(pending)
		}
		return approved, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return id, err
	}
	if err = f.Close(); err != nil {
		return id, err
	}
	return id, writer.Save(path, id, 4096)
}
