// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/spf13/cobra"
	bolt "go.etcd.io/bbolt"
	"harmony-ops/internal/config"
	"harmony-ops/internal/games"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func gameGroup() *cobra.Command {
	group := &cobra.Command{Use: "game", Short: "Integrate game resources, player callbacks and store orders"}
	var app, key string
	group.PersistentFlags().StringVar(&app, "app-id", "", "game application ID")
	group.MarkPersistentFlagRequired("app-id")
	group.PersistentFlags().StringVar(&key, "sign-key", "", "game service private key file")
	group.MarkPersistentFlagRequired("sign-key")
	var resources string
	sync := &cobra.Command{Use: "sync-resources", Short: "Submit game resource uploads or removals", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		k, err := games.ReadPrivate(key)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(resources)
		if err != nil {
			return err
		}
		n, err := games.Sync(cmd.Context(), app, k, data)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]int{"accepted": n})
	}}
	sync.Flags().StringVar(&resources, "file", "", "resources array JSON")
	sync.MarkFlagRequired("file")
	group.AddCommand(sync)
	var listen, backend, verify string
	serve := &cobra.Command{Use: "serve", Short: "Verify Huawei callbacks and route them to the game's own backend", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		u, err := url.Parse(backend)
		if err != nil || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
			return errors.New("backend requires HTTPS or loopback HTTP")
		}
		k, err := games.ReadPrivate(key)
		if err != nil {
			return err
		}
		pub, err := games.ReadPublic(verify)
		if err != nil {
			return err
		}
		store, err := config.Current()
		if err != nil {
			return err
		}
		dir, err := store.Init(config.Project)
		if err != nil {
			return err
		}
		db, err := bolt.Open(filepath.Join(dir, "game-orders.db"), 0600, &bolt.Options{Timeout: time.Second})
		if err != nil {
			return err
		}
		defer db.Close()
		client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		cb := &games.Callbacks{App: app, Public: pub, Private: k, DB: db, Backend: func(ctx context.Context, route string, body []byte, typ string) ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(u.String(), "/")+"/"+route, bytes.NewReader(body))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", typ)
			res, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return nil, errors.New("game backend returned unsuccessful status")
			}
			const limit = 4 << 20
			data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
			if len(data) > limit {
				return nil, errors.New("game backend response exceeds limit")
			}
			return data, err
		}}
		server := &http.Server{Handler: cb, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: time.Minute}
		l, err := net.Listen("tcp", listen)
		if err != nil {
			return err
		}
		defer l.Close()
		if err = json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{"listening": l.Addr().String(), "appId": app}); err != nil {
			return err
		}
		stop := context.AfterFunc(cmd.Context(), func() { _ = server.Close() })
		defer stop()
		err = server.Serve(l)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}}
	serve.Flags().StringVar(&listen, "listen", "127.0.0.1:9187", "callback listen address")
	serve.Flags().StringVar(&verify, "verify-key", "", "Huawei game verification public key")
	serve.MarkFlagRequired("verify-key")
	serve.Flags().StringVar(&backend, "backend", "", "game business backend URL")
	serve.MarkFlagRequired("backend")
	group.AddCommand(serve)
	return group
}
