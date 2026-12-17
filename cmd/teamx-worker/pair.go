package main

import (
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
)

var errExpired = errors.New("设备授权已过期。请在「设置 → 协作」为原设备续期后重连，无需重新配对")

var errDenied = errors.New("配对申请无效、已结束或已选择其他设备。请在「设置 → 协作」中重新添加设备")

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
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := c.Client.Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	if q.Action != "binding" && (res.StatusCode == http.StatusGone || res.StatusCode == http.StatusForbidden && q.Action != "status") {
		return result, errDenied
	}
	if res.StatusCode != 200 {
		return result, fmt.Errorf("Worker pairing HTTP %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result) != nil || result.ID == "" || !result.Scope.Valid() || !result.Scope.Execution || q.ID != result.ID {
		return result, link.ErrProtocol
	}
	return result, nil
}

type pendingPair struct {
	Identity identity
	ID       string
}

func pairDevice(ctx context.Context, c *link.Connector, id identity, pending, pairID string, writer *persistence.Writer) (identity, error) {
	var p pendingPair
	err := persistence.ReadJSON(pending, &p, 4096)
	if err == nil {
		if p.Identity.Origin != c.Origin || p.ID == "" || len(p.Identity.Key) < 26 {
			return id, link.ErrProtocol
		}
		// Recover a lost approval before replacing a stale application.
		approved, err := waitForPair(ctx, c, p, pairID)
		if !errors.Is(err, errDenied) {
			return approved, err
		}
		if err := os.Remove(pending); err != nil {
			return id, err
		}
		if pairID == "" || p.ID == pairID {
			return id, errDenied
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return id, err
	}
	if pairID == "" {
		return id, errors.New("首次连接请在「设置 → 协作」添加设备，复制带 --pair 的完整命令")
	}
	preview, err := pairCall(ctx, c, link.PairRequest{Action: "preview", ID: pairID}, id.Key)
	if err != nil {
		return id, err
	}
	id.Scope = preview.Scope
	p = pendingPair{id, pairID}
	h := c.Hello
	h.Scope = p.Identity.Scope
	if err = writer.Save(pending, p, 4096); err != nil {
		return id, err
	}
	_, err = pairCall(ctx, c, link.PairRequest{Action: "submit", ID: p.ID, Hello: h}, id.Key)
	if !errors.Is(err, errDenied) {
		// A lost submit response can still have created the candidate.
		id, err = waitForPair(ctx, c, p, pairID)
	}
	if errors.Is(err, errDenied) {
		_ = os.Remove(pending)
	}
	return id, err
}

func waitForPair(ctx context.Context, c *link.Connector, p pendingPair, pairID string) (identity, error) {
	id := p.Identity
	shownCode, waiting := false, false
	for {
		result, e := pairCall(ctx, c, link.PairRequest{Action: "status", ID: p.ID}, id.Key)
		if e != nil {
			return id, e
		}
		if result.Scope != id.Scope {
			return id, link.ErrProtocol
		}
		if result.Approved {
			return id, nil
		}
		if pairID != "" && p.ID != pairID {
			return id, errors.New("此设备仍有待确认的申请。请先在原网页取消或完成配对")
		}
		if result.Code != "" && !shownCode {
			if len(result.Code) != 8 || strings.Trim(result.Code, link.PairAlphabet) != "" {
				return id, link.ErrProtocol
			}
			fmt.Printf("服务  %s\n账号  %q\n空间  %q\n", c.Origin, id.Scope.Account, id.Scope.Space)
			fmt.Println("设备授权有效期为 24 小时，每次协作需单独授权仓库。")
			fmt.Println("执行任务时，Codex 可接收源码和任务内容，并调用模型和协作工具。")
			fmt.Printf("\n请仅在你发起申请的 TeamX 网页输入配对码：\n\n    %s-%s\n\n", result.Code[:4], result.Code[4:])
			fmt.Printf("配对申请于 %s 到期。请勿分享配对码。\n", result.Expires.Local().Format("15:04:05"))
			shownCode = true
		}
		if result.Code == "" && !waiting {
			fmt.Println("配对码已验证，请在网页确认绑定。")
			waiting = true
		}
		select {
		case <-ctx.Done():
			return id, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// Assignment receipts and Codex sessions belong to a single device key.
// Existing devices keep their original directory for recovery.
func (id identity) executionRoot(dir string) string {
	if id.Isolated {
		return filepath.Join(dir, "device-"+link.Fingerprint(id.Key))
	}
	return dir
}

func checkBinding(ctx context.Context, c *link.Connector, id identity) (link.BindingState, error) {
	result, err := pairCall(ctx, c, link.PairRequest{Action: "binding", ID: link.Fingerprint(id.Key)}, id.Key)
	if err != nil {
		return "", err
	}
	if result.Scope != id.Scope {
		return "", link.ErrProtocol
	}
	switch result.Binding {
	case link.BindingActive, link.BindingExpired, link.BindingRevoked:
		return result.Binding, nil
	default:
		return "", link.ErrProtocol
	}
}

func deviceIdentity(ctx context.Context, c *link.Connector, dir string, interactive bool, pairID string) (identity, error) {
	path := filepath.Join(dir, "device.json")
	pending := filepath.Join(dir, "pairing.json")
	writer := persistence.NewWriter(persistence.DefaultOperations())
	var id identity
	var previous *identity
	if err := persistence.ReadJSON(path, &id, 4096); err == nil {
		if id.Origin != c.Origin || len(id.Key) < 26 || !id.Scope.Valid() || interactive && !id.Scope.Execution || !interactive && id.Scope != c.Hello.Scope {
			return id, errors.New("device bound to another origin or scope, use a fresh private directory")
		}
		if !interactive {
			return id, nil
		}
		if pairID == "" {
			// An interrupted replacement can have a pending approval alongside
			// the old device.json. Ordinary reconnects need no extra handshake.
			if _, err := os.Stat(pending); errors.Is(err, os.ErrNotExist) {
				return id, nil
			} else if err != nil {
				return id, err
			}
		}
		state, err := checkBinding(ctx, c, id)
		if err != nil {
			return id, fmt.Errorf("无法核实已有设备的授权状态，已保留原记录。请检查服务连接及版本：%w", err)
		}
		switch state {
		case link.BindingActive:
			fmt.Println("设备已绑定，无需重新配对。正在使用原绑定重连。")
			return id, nil
		case link.BindingExpired:
			return id, errExpired
		case link.BindingRevoked:
			old := id
			previous = &old
			fmt.Println("原设备已解除绑定，正在重新配对。")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return id, err
	}
	id = identity{Origin: c.Origin, Key: rand.Text(), Scope: c.Hello.Scope, Isolated: previous != nil}
	if interactive {
		approved, err := pairDevice(ctx, c, id, pending, pairID, writer)
		if err != nil {
			return id, err
		}
		if previous != nil {
			if previous.Key == approved.Key || !approved.Isolated {
				return id, link.ErrProtocol
			}
			archive := filepath.Join(dir, "revoked-"+link.Fingerprint(previous.Key)+".json")
			if err := writer.Save(archive, previous, 4096); err != nil {
				return id, err
			}
		}
		// The execution slot is locked for the entire pairing. Keep the pending
		// credential recoverable until the final identity is durably installed.
		if err = writer.Save(path, approved, 4096); err == nil {
			_ = os.Remove(pending)
			fmt.Println("设备已绑定。")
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
