package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"compute-pilot/internal/protocol"
)

const pluginGuideFetchTimeout = 3 * time.Second

type coreGuideEntry struct {
	slug       string
	title      string
	summary    string
	whenToRead string
	content    string
}

func coreGuideEntries() []coreGuideEntry {
	ver := protocol.ServerVersion
	return []coreGuideEntry{
		{
			slug:       "overview",
			title:      "平台全景、架构分工与运行契约",
			summary:    "讲清 Compute Pilot 微内核常驻服务端、独立薄 CLI、桌面壳与垂直场景插件之间的职责边界与数据布局",
			whenToRead: "首次接触本算力调度体系，或在新会话中快速建立全局心智模型时必读",
			content: fmt.Sprintf(`# Compute Pilot 平台全景与架构分工（服务端 v%s）

## 一、这套体系是什么

Compute Pilot 是一套**微内核宿主 + 垂直场景插件**的个人算力调度平台。它把「通用进程与通信基础设施」和「具体云算力 / AI 应用业务逻辑」彻底物理拆分：

1. **常驻服务端（`+"`compute-pilotd`"+`）—— 领域无关微内核宿主**
   - 固定监听本机回环地址（默认 `+"`127.0.0.1:8189`"+`），启动时自动生成并持久化长期 API 密钥（`+"`X-API-Key`"+`）。
   - 负责加载与托管已安装的场景插件子进程、为每个插件分配独立数据目录、挂载插件静态 Web UI（`+"`/plugins/<id>/ui/`"+`）与私有接口（`+"`/api/plugins/<id>/*`"+`）、转发通用动作、推送 WebSocket 实时事件，以及**实时聚合服务端与各场景插件的指南目录**。
   - **绝对领域无关**：服务端本体不包含任何具体云厂商、GPU 型号、模型目录或网盘逻辑。

2. **垂直场景插件（独立子进程）—— 业务完全自治**
   - 每个场景插件都是一个自包含的垂直业务包，自带完整业务逻辑、云端算力调度、凭证与数据持久化、专属前端界面与**专属领域指南**。
   - 当你安装或升级某个场景插件后，服务端无需改动即可自动把该插件的能力与最新指南暴露给桌面端和 CLI。

3. **独立薄命令行（`+"`compute-pilot`"+`）—— 人机双模控制入口**
   - 零 GUI 依赖的独立可执行程序，通过本机 HTTP+JSON 直连常驻服务端，**绝不偷偷在后台自拉起服务端**。
   - 严格遵循 `+"`--help`"+` 与 `+"`guide`"+` 分职：`+"`--help`"+` 只管参数速查，`+"`guide`"+` 从服务端实时拉取本体系与全部插件的最新指南，随服务端与插件升级自动同步。

4. **桌面客户端与外部消费应用**
   - 桌面端负责托管服务端启停、密钥展示/轮换、插件商店一键安装升级与嵌入场景插件界面。
   - 外部专业客户端（如画图或推理前端）直接访问各运行实例映射到本地回环的端口地址，与本调度平台松耦合协作。

## 二、数据与配置目录原则

- **便携隔离**：服务端配置、输出产物、已安装插件包以及各插件私有数据均落在独立数据目录中；各插件的数据彼此隔离、不写脏系统全局配置。
- **长期连接契约**：服务端监听地址与长期 API 密钥持久化在服务端配置文件中，重启服务端后地址与密钥保持不变，薄 CLI 与自动化脚本无需重复授权；必要时可通过桌面端设置或启动参数显式轮换密钥。
- **安全红线**：所有敏感凭证仅保存在本地私有目录中，对外接口只返回脱敏状态，严禁在日志、页面或公共代码里回显明文凭据。

## 三、新会话推荐阅读顺序

1. 先运行 `+"`compute-pilot guide`"+` 查看当前已安装的所有核心指南与场景插件指南目录。
2. 需要动手调接口或维护配置时，读 `+"`compute-pilot guide cli`"+`。
3. 针对当前主力场景插件的日常运维、模型/网盘/离线打包细节，直接阅读对应插件的专属指南（例如 `+"`compute-pilot guide <插件ID>/overview`"+`）。
`, ver),
		},
		{
			slug:       "cli",
			title:      "薄 CLI 直连鉴权、通用转发与人机双模用法",
			summary:    "面向开发者与 AI 代理的操作实操：直连配置、探活、动作执行、领域无关 plugin-api 转发与语义化退出码",
			whenToRead: "准备用命令行查询状态、维护插件配置、触发动作或排查连接问题时必读",
			content: fmt.Sprintf(`# Compute Pilot 薄 CLI 使用与通用转发指南（服务端 v%s）

## 一、直连服务端与探活

CLI 直接对接常驻服务端 `+"`compute-pilotd`"+`，不经过桌面端，也不隐式启动后台进程：

- 配置服务端地址与长期密钥（一次性保存在 CLI 便携配置中）：
  `+"`compute-pilot config set --server http://127.0.0.1:8189 --api-key <SERVER_API_KEY>`"+`
- 查看当前 CLI 配置（仅显示是否已设密钥，不回显明文）：
  `+"`compute-pilot config show`"+`
- 验证服务端连通性与版本：
  `+"`compute-pilot ping`"+`
- 临时覆盖连接参数（不改落盘配置）：
  使用全局参数 `+"`--server <URL>`"+`、`+"`--api-key <KEY>`"+`、`+"`--data-dir <DIR>`"+`。

## 二、通用生命周期与状态查询

- 列出已安装场景插件与支持的动作：`+"`compute-pilot plugins`"+`
- 查看全部活跃实例与状态：`+"`compute-pilot instances`"+`（别名 `+"`status`"+`）
- 启动/停止实例：`+"`compute-pilot start [--plugin <id>] ...`"+` / `+"`compute-pilot stop [--instance <id|all>]`"+`
- 调用任意插件动作：`+"`compute-pilot action <动作名> [--plugin <id>] [--params-json <json>|--params-file <路径|->]`"+`

## 三、领域无关接口透传（`+"`plugin-api`"+` / `+"`api`"+`）

凡是某个场景插件自己提供的私有 HTTP+JSON 路由（模型库、账号池、开关偏好、便携凭证状态等），都无需修改 CLI 本体，直接通过通用透传命令调用：

`+"```"+`text
compute-pilot plugin-api [--plugin <id>] [--method GET|POST|PUT|PATCH|DELETE] \
  [--query k=v] [--body-json <json> | --body-file <路径|->] [--long] <子路径>
`+"```"+`

- 不传 `+"`--plugin`"+` 时自动路由到服务端默认插件。
- 不传 `+"`--method`"+` 时：无请求体默认 `+"`GET`"+`，传入 `+"`--body-json`"+` 或 `+"`--body-file`"+` 时自动默认 `+"`POST`"+`。
- 含中文、多行文本或特殊字符的复杂 JSON 强烈建议使用 `+"`--body-file <文件>`"+` 或 `+"`--body-file -`"+`（stdin 管道），避免 Shell 转义踩坑。

## 四、实时获取服务端与插件指南

- 列出完整目录（服务端核心 + 全部已安装插件）：`+"`compute-pilot guide`"+`
- 仅查看指定插件的指南目录：`+"`compute-pilot guide --plugin <插件ID>`"+`
- 读取核心主题全文：`+"`compute-pilot guide <主题名>`"+`
- 读取插件主题全文：`+"`compute-pilot guide <插件ID>/<主题名>`"+` 或 `+"`compute-pilot guide --plugin <插件ID> <主题名>`"+`
- 机器消费结构化输出：任意命令前加全局开关 `+"`--json`"+`。

## 五、语义化退出码

| 退出码 | 含义 | 处理建议 |
| :--- | :--- | :--- |
| `+"`0`"+` | 执行成功 | 正常继续 |
| `+"`2`"+` | 参数或用法错误 | 检查子命令、标志或 JSON 语法 |
| `+"`3`"+` | 常驻服务端不可达 | 确认桌面端或 `+"`compute-pilotd`"+` 已显式启动，核对地址端口 |
| `+"`4`"+` | 运行期或业务失败 | 查看错误信息（如鉴权失败、插件业务校验未通过或云端异常） |
`, ver),
		},
		{
			slug:       "plugin-contract",
			title:      "场景插件协议、子进程隔离与动态指南接入规范",
			summary:    "说明外部垂直场景插件如何被宿主发现加载、暴露私有路由与 UI，以及如何提供随版本演进的插件专属指南",
			whenToRead: "开发新场景插件、维护现有插件协议，或为插件新增/更新领域指南时必读",
			content: fmt.Sprintf(`# 垂直场景插件协议与动态指南接入规范（服务端 v%s）

## 一、自治边界

每个垂直场景插件以独立可执行程序包形式安装在数据目录的插件区下，由宿主 `+"`compute-pilotd`"+` 统一启动、保活与优雅停机：

- **独立数据目录**：宿主在初始化插件时下发专属 `+"`DataDir`"+`，插件的所有状态、配置、便携凭证与密钥必须保存在该目录内，做到换机随数据迁移、绝不污染宿主机全局环境。
- **私有 API 挂载**：插件提供的 HTTP 路由自动挂载在 `+"`/api/plugins/<插件ID>/*`"+`，统一受宿主回环鉴权保护。
- **自托管 UI 挂载**：插件自带前端资源挂载在 `+"`/plugins/<插件ID>/ui/*`"+`，由桌面端无感知嵌入展示。
- **动作协议**：插件在清单中声明支持的动作名列表，供通用 `+"`POST /api/plugins/<id>/actions/<action>`"+` 与 CLI `+"`action`"+` 调用。

## 二、插件自带动态指南契约（`+"`GET /guide`"+`）

为了让宿主完全保持领域无关、同时让人类和 AI 随时读到最新业务文档，场景插件只需在自己的私有 HTTP 路由上实现以下两个只读端点即可自动接入总指南：

1. **目录端点 `+"`GET /guide`"+`**
   - 返回 JSON：包含 `+"`version`"+` 与 `+"`topics`"+` 数组；每个主题包含 `+"`id`"+`（插件内短标识）、`+"`title`"+`、`+"`summary`"+`、`+"`when_to_read`"+`。
2. **正文端点 `+"`GET /guide/<slug>`"+`**
   - 返回 JSON：包含该主题元数据与完整 Markdown 正文 `+"`content`"+`；主题不存在时返回 `+"`404`"+`。

## 三、宿主自动聚合行为

- 当调用方请求 `+"`GET /api/guide`"+` 时，宿主会实时汇总核心指南并并发拉取所有已加载插件的 `+"`GET /guide`"+`，自动给插件主题加上 `+"`<插件ID>/<slug>`"+` 命名空间，附上插件名称、当前版本号与直查命令。
- 若某个旧版插件尚未实现 `+"`/guide`"+`，宿主会静默跳过该插件而不影响其他主题展示，保持完全向后兼容。
- 每次升级插件版本后，指南内容随新版插件二进制立刻生效，无需升级服务端或 CLI。
`, ver),
		},
	}
}

func (s *Server) coreGuideSummaries() []protocol.GuideTopicSummary {
	entries := coreGuideEntries()
	out := make([]protocol.GuideTopicSummary, 0, len(entries))
	for _, e := range entries {
		out = append(out, protocol.GuideTopicSummary{
			ID:         e.slug,
			Title:      e.title,
			Summary:    e.summary,
			WhenToRead: e.whenToRead,
			Source:     "server",
			SourceName: "Compute Pilot Core",
			Version:    protocol.ServerVersion,
			Command:    "compute-pilot guide " + e.slug,
		})
	}
	return out
}

func (s *Server) lookupCoreGuide(slug string) (protocol.GuideArticleResponse, bool) {
	target := strings.ToLower(strings.TrimSpace(slug))
	for _, e := range coreGuideEntries() {
		if e.slug == target {
			return protocol.GuideArticleResponse{
				GuideTopicSummary: protocol.GuideTopicSummary{
					ID:         e.slug,
					Title:      e.title,
					Summary:    e.summary,
					WhenToRead: e.whenToRead,
					Source:     "server",
					SourceName: "Compute Pilot Core",
					Version:    protocol.ServerVersion,
					Command:    "compute-pilot guide " + e.slug,
				},
				Content: strings.TrimSpace(e.content),
			}, true
		}
	}
	return protocol.GuideArticleResponse{}, false
}

// memResponseWriter captures an in-process or reverse-proxied plugin HTTP response cleanly
// without importing net/http/httptest into production binaries.
type memResponseWriter struct {
	header http.Header
	buf    bytes.Buffer
	status int
}

func newMemResponseWriter() *memResponseWriter {
	return &memResponseWriter{header: make(http.Header)}
}

func (m *memResponseWriter) Header() http.Header { return m.header }

func (m *memResponseWriter) WriteHeader(code int) {
	if m.status == 0 {
		m.status = code
	}
}

func (m *memResponseWriter) Write(b []byte) (int, error) {
	if m.status == 0 {
		m.status = http.StatusOK
	}
	return m.buf.Write(b)
}

func (m *memResponseWriter) Flush() {}

func (s *Server) fetchPluginGuideIndex(ctx context.Context, p protocol.PluginSummary) ([]protocol.GuideTopicSummary, bool) {
	h := s.backend.PluginHTTPHandler(p.ID)
	if h == nil {
		return nil, false
	}
	qCtx, cancel := context.WithTimeout(ctx, pluginGuideFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, "http://plugin.local/guide", nil)
	if err != nil {
		return nil, false
	}
	rec := newMemResponseWriter()
	h.ServeHTTP(rec, req)
	if rec.status != http.StatusOK {
		return nil, false
	}
	var parsed protocol.GuideIndexResponse
	if err := json.Unmarshal(rec.buf.Bytes(), &parsed); err != nil {
		return nil, false
	}
	out := make([]protocol.GuideTopicSummary, 0, len(parsed.Topics))
	ver := strings.TrimSpace(parsed.Version)
	if ver == "" {
		ver = p.Version
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = p.ID
	}
	for _, t := range parsed.Topics {
		localSlug := strings.Trim(strings.TrimSpace(t.ID), "/")
		if localSlug == "" {
			continue
		}
		nsID := localSlug
		if !strings.HasPrefix(nsID, p.ID+"/") {
			nsID = p.ID + "/" + localSlug
		}
		out = append(out, protocol.GuideTopicSummary{
			ID:         nsID,
			Title:      t.Title,
			Summary:    t.Summary,
			WhenToRead: t.WhenToRead,
			Source:     p.ID,
			SourceName: name,
			Version:    ver,
			Command:    "compute-pilot guide " + nsID,
		})
	}
	return out, true
}

func (s *Server) fetchPluginGuideArticle(ctx context.Context, p protocol.PluginSummary, slug string) (protocol.GuideArticleResponse, int, error) {
	h := s.backend.PluginHTTPHandler(p.ID)
	if h == nil {
		return protocol.GuideArticleResponse{}, http.StatusNotFound, fmt.Errorf("plugin %q has no HTTP handler", p.ID)
	}
	cleanSlug := strings.Trim(strings.TrimSpace(slug), "/")
	if cleanSlug == "" || strings.Contains(cleanSlug, "..") {
		return protocol.GuideArticleResponse{}, http.StatusBadRequest, fmt.Errorf("invalid guide topic %q", slug)
	}
	qCtx, cancel := context.WithTimeout(ctx, pluginGuideFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, "http://plugin.local/guide/"+url.PathEscape(cleanSlug), nil)
	if err != nil {
		return protocol.GuideArticleResponse{}, http.StatusInternalServerError, err
	}
	rec := newMemResponseWriter()
	h.ServeHTTP(rec, req)
	if rec.status != http.StatusOK {
		if rec.status == http.StatusNotFound {
			return protocol.GuideArticleResponse{}, http.StatusNotFound, fmt.Errorf("plugin %q guide topic %q not found", p.ID, cleanSlug)
		}
		return protocol.GuideArticleResponse{}, http.StatusBadGateway, fmt.Errorf("plugin %q guide returned HTTP %d", p.ID, rec.status)
	}
	var art protocol.GuideArticleResponse
	if err := json.Unmarshal(rec.buf.Bytes(), &art); err != nil {
		return protocol.GuideArticleResponse{}, http.StatusBadGateway, fmt.Errorf("decode plugin %q guide: %w", p.ID, err)
	}
	nsID := p.ID + "/" + cleanSlug
	art.ID = nsID
	art.Source = p.ID
	if strings.TrimSpace(p.Name) != "" {
		art.SourceName = p.Name
	} else if art.SourceName == "" {
		art.SourceName = p.ID
	}
	if strings.TrimSpace(art.Version) == "" {
		art.Version = p.Version
	}
	art.Command = "compute-pilot guide " + nsID
	art.Content = strings.TrimSpace(art.Content)
	return art, http.StatusOK, nil
}

func (s *Server) findPluginSummary(pluginID string) (protocol.PluginSummary, bool) {
	resp := s.backend.Plugins()
	for _, p := range resp.Plugins {
		if p.ID == pluginID {
			return p, true
		}
	}
	return protocol.PluginSummary{}, false
}

func renderGuideIndexMarkdown(serverVer string, filterPlugin string, coreTopics []protocol.GuideTopicSummary, pluginGroups []struct {
	plugin protocol.PluginSummary
	topics []protocol.GuideTopicSummary
}) string {
	var b strings.Builder
	if filterPlugin != "" {
		if len(pluginGroups) == 1 {
			pg := pluginGroups[0]
			name := pg.plugin.Name
			if name == "" {
				name = pg.plugin.ID
			}
			fmt.Fprintf(&b, "# 场景插件指南目录：%s（`%s` v%s）\n\n", name, pg.plugin.ID, pg.plugin.Version)
			if len(pg.topics) == 0 {
				b.WriteString("该插件当前版本暂未提供内置指南。\n")
				return strings.TrimSpace(b.String())
			}
			writeGuideTopicList(&b, pg.topics)
			return strings.TrimSpace(b.String())
		}
	}

	fmt.Fprintf(&b, "# Compute Pilot 平台指南目录（服务端 v%s）\n\n", serverVer)
	b.WriteString("> 指南由常驻服务端与已安装场景插件实时下发，随版本自动更新，无需升级命令行。\n\n")

	if len(coreTopics) > 0 {
		fmt.Fprintf(&b, "## 一、核心平台指南（Compute Pilot Core v%s）\n\n", serverVer)
		writeGuideTopicList(&b, coreTopics)
		b.WriteString("\n")
	}

	if len(pluginGroups) > 0 {
		b.WriteString("## 二、已安装场景插件指南\n\n")
		for _, pg := range pluginGroups {
			name := pg.plugin.Name
			if name == "" {
				name = pg.plugin.ID
			}
			fmt.Fprintf(&b, "### %s（`%s` v%s）\n\n", name, pg.plugin.ID, pg.plugin.Version)
			if len(pg.topics) == 0 {
				b.WriteString("- 当前版本未提供内置指南。\n\n")
				continue
			}
			writeGuideTopicList(&b, pg.topics)
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func writeGuideTopicList(b *strings.Builder, topics []protocol.GuideTopicSummary) {
	for _, t := range topics {
		fmt.Fprintf(b, "- **`%s`**（%s）：%s\n", t.ID, t.Title, t.Summary)
		if strings.TrimSpace(t.WhenToRead) != "" {
			fmt.Fprintf(b, "  - 建议时机：%s\n", t.WhenToRead)
		}
		if strings.TrimSpace(t.Command) != "" {
			fmt.Fprintf(b, "  - 获取全文：`%s`\n", t.Command)
		}
	}
}

func (s *Server) buildGuideIndex(ctx context.Context, filterPlugin string) (protocol.GuideIndexResponse, int, error) {
	filterPlugin = strings.TrimSpace(filterPlugin)
	pluginsResp := s.backend.Plugins()
	plugins := append([]protocol.PluginSummary(nil), pluginsResp.Plugins...)
	sort.Slice(plugins, func(i, j int) bool { return plugins[i].ID < plugins[j].ID })

	var coreTopics []protocol.GuideTopicSummary
	var allTopics []protocol.GuideTopicSummary
	var groups []struct {
		plugin protocol.PluginSummary
		topics []protocol.GuideTopicSummary
	}

	if filterPlugin == "" {
		coreTopics = s.coreGuideSummaries()
		allTopics = append(allTopics, coreTopics...)
		for _, p := range plugins {
			pts, ok := s.fetchPluginGuideIndex(ctx, p)
			if !ok {
				continue
			}
			groups = append(groups, struct {
				plugin protocol.PluginSummary
				topics []protocol.GuideTopicSummary
			}{plugin: p, topics: pts})
			allTopics = append(allTopics, pts...)
		}
		return protocol.GuideIndexResponse{
			ServerVersion: protocol.ServerVersion,
			Source:        "aggregated",
			Version:       protocol.ServerVersion,
			Topics:        allTopics,
			Markdown:      renderGuideIndexMarkdown(protocol.ServerVersion, "", coreTopics, groups),
		}, http.StatusOK, nil
	}

	if strings.EqualFold(filterPlugin, "server") || strings.EqualFold(filterPlugin, "core") {
		coreTopics = s.coreGuideSummaries()
		return protocol.GuideIndexResponse{
			ServerVersion: protocol.ServerVersion,
			Source:        "server",
			Version:       protocol.ServerVersion,
			Topics:        coreTopics,
			Markdown:      renderGuideIndexMarkdown(protocol.ServerVersion, "", coreTopics, nil),
		}, http.StatusOK, nil
	}

	target, found := s.findPluginSummary(filterPlugin)
	if !found {
		return protocol.GuideIndexResponse{}, http.StatusNotFound, fmt.Errorf("plugin %q not installed", filterPlugin)
	}
	pts, _ := s.fetchPluginGuideIndex(ctx, target)
	groups = append(groups, struct {
		plugin protocol.PluginSummary
		topics []protocol.GuideTopicSummary
	}{plugin: target, topics: pts})
	return protocol.GuideIndexResponse{
		ServerVersion: protocol.ServerVersion,
		Source:        target.ID,
		Version:       target.Version,
		Topics:        pts,
		Markdown:      renderGuideIndexMarkdown(protocol.ServerVersion, target.ID, nil, groups),
	}, http.StatusOK, nil
}

func (s *Server) handleGuideIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	filterPlugin := strings.TrimSpace(r.URL.Query().Get("plugin"))
	idx, status, err := s.buildGuideIndex(r.Context(), filterPlugin)
	if err != nil {
		writeError(w, status, "GUIDE_NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, idx)
}

func (s *Server) handleGuideArticle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	rawTopic := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/guide/"), "/")
	filterPlugin := strings.TrimSpace(r.URL.Query().Get("plugin"))
	if rawTopic == "" || strings.EqualFold(rawTopic, "list") {
		idx, status, err := s.buildGuideIndex(r.Context(), filterPlugin)
		if err != nil {
			writeError(w, status, "GUIDE_NOT_FOUND", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, idx)
		return
	}

	if filterPlugin != "" && !strings.EqualFold(filterPlugin, "server") && !strings.EqualFold(filterPlugin, "core") {
		target, found := s.findPluginSummary(filterPlugin)
		if !found {
			writeError(w, http.StatusNotFound, "PLUGIN_NOT_FOUND", fmt.Sprintf("plugin %q not installed", filterPlugin))
			return
		}
		slug := strings.TrimPrefix(rawTopic, filterPlugin+"/")
		art, status, err := s.fetchPluginGuideArticle(r.Context(), target, slug)
		if err != nil {
			writeError(w, status, "GUIDE_NOT_FOUND", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, art)
		return
	}

	if pluginID, slug, hasSlash := strings.Cut(rawTopic, "/"); hasSlash {
		target, found := s.findPluginSummary(pluginID)
		if !found {
			writeError(w, http.StatusNotFound, "PLUGIN_NOT_FOUND", fmt.Sprintf("plugin %q not installed", pluginID))
			return
		}
		art, status, err := s.fetchPluginGuideArticle(r.Context(), target, slug)
		if err != nil {
			writeError(w, status, "GUIDE_NOT_FOUND", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, art)
		return
	}

	if art, ok := s.lookupCoreGuide(rawTopic); ok {
		writeJSON(w, http.StatusOK, art)
		return
	}

	// Convenience: `compute-pilot guide <plugin_id>` returns that plugin's guide catalog.
	if target, found := s.findPluginSummary(rawTopic); found {
		idx, status, err := s.buildGuideIndex(r.Context(), target.ID)
		if err != nil {
			writeError(w, status, "GUIDE_NOT_FOUND", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, protocol.GuideArticleResponse{
			GuideTopicSummary: protocol.GuideTopicSummary{
				ID:         target.ID,
				Title:      target.Name + " 指南目录",
				Summary:    fmt.Sprintf("已安装场景插件 %s 的全部内置主题目录", target.ID),
				Source:     target.ID,
				SourceName: target.Name,
				Version:    target.Version,
				Command:    "compute-pilot guide --plugin " + target.ID,
			},
			Content: idx.Markdown,
		})
		return
	}

	writeError(w, http.StatusNotFound, "GUIDE_NOT_FOUND", fmt.Sprintf("unknown guide topic %q (run 'compute-pilot guide' to list available topics)", rawTopic))
}
