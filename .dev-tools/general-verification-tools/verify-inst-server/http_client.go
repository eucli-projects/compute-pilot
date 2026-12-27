package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	apiKeyHeader        = "X-API-Key"
	probeRequestTimeout = 15 * time.Second
)

type probeClient struct {
	httpCli *http.Client
}

func newProbeClient() *probeClient {
	return &probeClient{
		httpCli: &http.Client{
			Timeout: probeRequestTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *probeClient) CloseIdleConnections() {
	c.httpCli.CloseIdleConnections()
}

type httpReply struct {
	Status int
	Body   []byte
}

func (c *probeClient) do(ctx context.Context, method, fullURL, apiKey string, reqBody any) (httpReply, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return httpReply{}, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return httpReply{}, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if apiKey != "" {
		req.Header.Set(apiKeyHeader, apiKey)
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return httpReply{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpReply{}, err
	}
	return httpReply{Status: resp.StatusCode, Body: raw}, nil
}

func (c *probeClient) requireStatus(ctx context.Context, method, fullURL, apiKey string, reqBody any, want int) ([]byte, error) {
	rep, err := c.do(ctx, method, fullURL, apiKey, reqBody)
	if err != nil {
		return nil, fmt.Errorf("%s %s 请求失败：%w", method, fullURL, err)
	}
	if rep.Status != want {
		return rep.Body, fmt.Errorf("%s %s 返回 HTTP %d（期望 %d）：%s", method, fullURL, rep.Status, want, strings.TrimSpace(string(rep.Body)))
	}
	return rep.Body, nil
}

func (c *probeClient) getJSON(ctx context.Context, fullURL, apiKey string, out any) error {
	raw, err := c.requireStatus(ctx, http.MethodGet, fullURL, apiKey, nil, http.StatusOK)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("解析 %s JSON 失败：%w（body=%s）", fullURL, err, strings.TrimSpace(string(raw)))
		}
	}
	return nil
}

func (c *probeClient) postJSON(ctx context.Context, fullURL, apiKey string, reqBody any, out any) error {
	raw, err := c.requireStatus(ctx, http.MethodPost, fullURL, apiKey, reqBody, http.StatusOK)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("解析 %s JSON 失败：%w（body=%s）", fullURL, err, strings.TrimSpace(string(raw)))
		}
	}
	return nil
}
