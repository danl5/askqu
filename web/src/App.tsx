import {
  createContext,
  useContext,
  useEffect,
  useState,
  type FormEvent,
  type ReactNode,
} from 'react'
import {
  BrowserRouter,
  Link,
  NavLink,
  Outlet,
  Route,
  Routes,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { api, ApiError, errorMessage, getApiToken, getDevUser, setApiToken, setDevUser } from './api'
import type {
  AccessRequest,
  DiscoverSource,
  DocumentDetail,
  DocumentRecord,
  AdminGroup,
  AdminUser,
  APITokenInfo,
  GitHubSourceConfig,
  GitHubSourceStatus,
  KBGroup,
  Me,
  QualityStats,
  SearchResponse,
  SourceSyncRun,
  SourcesResponse,
  SummaryJob,
  UserSource,
  WorkspaceResponse,
} from './types'

const docTypeOptions = ['note', 'howto', 'runbook', 'reference', 'faq', 'adr', 'postmortem']
const docTypeLabels: Record<string, string> = {
  reference: '参考',
  howto: 'How-to',
  runbook: 'Runbook',
  adr: 'ADR',
  faq: 'FAQ',
  postmortem: '复盘',
  note: '笔记',
}
const statusMeta: Record<string, { label: string; tone: string }> = {
  draft: { label: '草稿', tone: 'slate' },
  active: { label: '生效', tone: 'green' },
  deprecated: { label: '已过期', tone: 'amber' },
  superseded: { label: '已被替代', tone: 'amber' },
  source_deleted: { label: '源已删除', tone: 'red' },
}
const summaryStatusMeta: Record<string, { label: string; tone: string }> = {
  running: { label: '进行中', tone: 'blue' },
  succeeded: { label: '已完成', tone: 'green' },
  partial: { label: '部分成功', tone: 'amber' },
  failed: { label: '失败', tone: 'red' },
  cancelled: { label: '已取消', tone: 'slate' },
}

type Identity = { user: string; signOut: () => void }
const IdentityContext = createContext<Identity | null>(null)
type Theme = 'night' | 'day'

function useIdentity(): Identity {
  const ctx = useContext(IdentityContext)
  if (!ctx) throw new Error('identity context missing')
  return ctx
}

export default function App() {
  const [user, setUser] = useState(getDevUser())
  const [theme, setTheme] = useState<Theme>(() => {
    try { return localStorage.getItem('kb.theme') === 'day' ? 'day' : 'night' } catch { return 'night' }
  })
  const [mustChangePassword, setMustChangePassword] = useState(false)
  const [checkingIdentity, setCheckingIdentity] = useState(Boolean(getDevUser()))
  useEffect(() => {
    if (!user) {
      setCheckingIdentity(false)
      return
    }
    let alive = true
    api<Me>('/api/me')
      .then((me) => {
        if (!alive) return
        setMustChangePassword(Boolean(me.must_change_password))
        setCheckingIdentity(false)
      })
      .catch(() => {
        if (alive) setCheckingIdentity(false)
      })
    return () => { alive = false }
  }, [user])
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem('kb.theme', theme) } catch { /* storage can be unavailable */ }
  }, [theme])
  if (!user) {
    return (
      <LoginPage
        onLogin={(value, mustChange) => {
          setDevUser(value)
          setUser(value)
          setMustChangePassword(mustChange)
          setCheckingIdentity(false)
        }}
      />
    )
  }
  if (checkingIdentity) {
    return <div className="auth-loading"><img src="/askqu-mark.svg" alt="" width={52} height={52} /><p>正在唤醒问渠…</p></div>
  }
  if (mustChangePassword) {
    return (
      <ChangePasswordPage
        user={user}
        onDone={() => setMustChangePassword(false)}
        onSignOut={() => {
          setDevUser('')
          setApiToken('')
          setUser('')
          setMustChangePassword(false)
        }}
      />
    )
  }
  return (
    <BrowserRouter>
      <IdentityContext.Provider
        value={{
          user,
          signOut: () => {
            setDevUser('')
            setApiToken('')
            setUser('')
            setMustChangePassword(false)
          },
        }}
      >
        <Routes>
          <Route element={<Layout theme={theme} setTheme={setTheme} />}>
            <Route path="/" element={<SearchPage />} />
            <Route path="/docs" element={<DocsPage />} />
            <Route path="/docs/new" element={<NewDocPage />} />
            <Route path="/docs/:id" element={<DocDetailPage />} />
            <Route path="/docs/:id/edit" element={<EditDocPage />} />
            <Route path="/sources" element={<SourcesPage />} />
            <Route path="/workspace" element={<WorkspacePage />} />
            <Route path="/account" element={<AccountPage />} />
            <Route path="/admin" element={<AdminPage />} />
            <Route path="*" element={<NotFound />} />
          </Route>
        </Routes>
      </IdentityContext.Provider>
    </BrowserRouter>
  )
}

type LoginMode = 'password' | 'token' | 'dev'

function LoginStory({ compact = false }: { compact?: boolean }) {
  return (
    <section className={`login-story${compact ? ' compact' : ''}`}>
      <img className="login-story-mark" src="/askqu-mark.svg" alt="" width={76} height={76} />
      <p className="eyebrow">ASKQU · 问渠</p>
      <h1>问渠</h1>
      <p className="login-quote">“问渠那得清如许？<br />为有源头活水来。”</p>
      <p className="login-copy">
        让知识有源头，让答案可追溯。<br />
        一个可检索、可治理、权限感知的团队知识底座。
      </p>
      <div className="login-points">
        <span>逐次权限校验</span>
        <span>源与版本可追溯</span>
        <span>Agent 与人都能读</span>
      </div>
    </section>
  )
}

function LoginPage({ onLogin }: { onLogin: (user: string, mustChangePassword: boolean) => void }) {
  const [mode, setMode] = useState<LoginMode>('password')
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [devValue, setDevValue] = useState('alice')
  const [token, setToken] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function finish(me: Me) {
    setDevUser(me.id)
    onLogin(me.id, Boolean(me.must_change_password))
  }

  async function submitPassword(e: FormEvent) {
    e.preventDefault()
    if (!username.trim() || !password) {
      setError('请输入用户名和密码。')
      return
    }
    setBusy(true); setError('')
    try {
      const res = await api<{ token: string }>('/api/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username: username.trim(), password }),
      })
      setApiToken(res.token)
      const me = await api<Me>('/api/me')
      await finish(me)
    } catch (err) {
      setError(errorMessage(err))
    } finally { setBusy(false) }
  }

  async function submitToken(e: FormEvent) {
    e.preventDefault()
    if (!token.trim()) { setError('请输入访问令牌。'); return }
    setBusy(true); setError('')
    const previousToken = getApiToken()
    const previousUser = getDevUser()
    setDevUser(''); setApiToken(token.trim())
    try {
      const me = await api<Me>('/api/me')
      await finish(me)
    } catch (err) {
      setApiToken(previousToken); setDevUser(previousUser)
      setError(errorMessage(err))
    } finally { setBusy(false) }
  }

  async function submitDev(e: FormEvent) {
    e.preventDefault()
    const next = devValue.trim()
    if (!next) { setError('请输入开发身份。'); return }
    setBusy(true); setError('')
    const previousUser = getDevUser()
    setApiToken(''); setDevUser(next)
    try {
      const me = await api<Me>('/api/me')
      await finish(me)
    } catch (err) {
      setDevUser(previousUser)
      setError(errorMessage(err))
    } finally { setBusy(false) }
  }

  return (
    <div className="login-shell">
      <div className="login-aura" aria-hidden="true" />
      <LoginStory />
      <section className="login-card">
        <p className="login-kicker">进入工作台</p>
        <h2>欢迎回来</h2>
        <div className="login-methods" role="tablist" aria-label="登录方式">
          {([
            ['password', '账号密码'],
            ['token', '访问令牌'],
            ['dev', '开发身份'],
          ] as [LoginMode, string][]).map(([key, label]) => (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={mode === key}
              className={`login-method${mode === key ? ' active' : ''}`}
              onClick={() => { setMode(key); setError('') }}
            >
              {label}
            </button>
          ))}
        </div>
        {mode === 'password' && (
          <form onSubmit={submitPassword} className="stack" aria-label="账号密码登录">
            <label>
              用户名
              <input
                autoFocus
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="admin"
                autoComplete="username"
              />
            </label>
            <label>
              密码
              <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="输入密码…" autoComplete="current-password" />
            </label>
            {error && <div className="alert error">{error}</div>}
            <button className="button primary" disabled={busy}>{busy ? '正在登录…' : '登录问渠'}</button>
            <div className="first-run-hint">
              <strong>首次启动</strong>
              <span>默认管理员 <code>admin</code>，初始密码 <code>admin</code>。首次登录后必须先修改密码。</span>
            </div>
          </form>
        )}
        {mode === 'token' && (
          <form onSubmit={submitToken} className="stack" aria-label="访问令牌登录">
            <label>
              个人访问令牌
              <input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="kb_..." autoComplete="off" />
            </label>
            {error && <div className="alert error">{error}</div>}
            <button className="button primary" disabled={busy}>{busy ? '正在验证…' : '使用令牌登录'}</button>
            <p className="login-hint">访问令牌可在已登录环境的 <code>/account</code> 创建。它仍然是 API / MCP 的主要凭据。</p>
          </form>
        )}
        {mode === 'dev' && (
          <form onSubmit={submitDev} className="stack" aria-label="开发身份登录">
            <label>
              开发身份（用户 ID）
              <input value={devValue} onChange={(e) => setDevValue(e.target.value)} placeholder="例如 alice" autoComplete="username" />
            </label>
            {error && <div className="alert error">{error}</div>}
            <button className="button primary" disabled={busy}>{busy ? '正在验证…' : '使用开发身份'}</button>
            <p className="login-hint">仅当服务以 <code>KB_DEV_AUTH=1</code> 启动时可用。不要把这个方式暴露到不受信任网络。</p>
          </form>
        )}
      </section>
    </div>
  )
}

function ChangePasswordPage({ user, onDone, onSignOut }: {
  user: string
  onDone: () => void
  onSignOut: () => void
}) {
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (newPassword.length < 8) { setError('新密码至少需要 8 个字符。'); return }
    if (newPassword !== confirmPassword) { setError('两次输入的新密码不一致。'); return }
    setBusy(true); setError('')
    try {
      await api('/api/auth/change-password', {
        method: 'POST',
        body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
      })
      onDone()
    } catch (err) {
      setError(errorMessage(err))
    } finally { setBusy(false) }
  }
  return (
    <div className="login-shell">
      <div className="login-aura" aria-hidden="true" />
      <LoginStory compact />
      <section className="login-card">
        <p className="login-kicker">首次登录 · 安全步骤</p>
        <h2>先给管理员换把钥匙</h2>
        <p className="muted">
          账号 <code>{user}</code> 仍在使用初始密码。设置新密码后才能进入 AskQu 工作台。
        </p>
        <form onSubmit={submit} className="stack" aria-label="修改初始密码">
          <label>
            当前密码
            <input type="password" value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} placeholder="初始密码" autoComplete="current-password" autoFocus />
          </label>
          <label>
            新密码（至少 8 个字符）
            <input type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} placeholder="设置一个只有你知道的密码…" autoComplete="new-password" />
          </label>
          <label>
            确认新密码
            <input type="password" value={confirmPassword} onChange={(e) => setConfirmPassword(e.target.value)} placeholder="再次输入新密码…" autoComplete="new-password" />
          </label>
          {error && <div className="alert error">{error}</div>}
          <button className="button primary" disabled={busy}>{busy ? '正在更新…' : '保存新密码并继续'}</button>
          <button type="button" className="button ghost" onClick={onSignOut}>退出登录</button>
        </form>
      </section>
    </div>
  )
}

function NavIcon({ kind }: { kind: 'search' | 'docs' | 'new' | 'sources' | 'account' | 'admin' | 'todo' }) {
  return (
    <svg className="nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {kind === 'search' && <><circle cx="11" cy="11" r="6.4" /><path d="m16 16 4.5 4.5" /></>}
      {kind === 'docs' && <><path d="M5 4.5h10l4 4V19.5H5z" /><path d="M15 4.5v4h4M8 12h8M8 15.5h6" /></>}
      {kind === 'new' && <path d="M12 5v14M5 12h14" />}
      {kind === 'todo' && <><path d="M5 4.5h14V19.5H5z" /><path d="m8.5 12 2.5 2.5 4.5-5" /></>}
      {kind === 'sources' && <><path d="M12 3v4M12 17v4M3 12h4M17 12h4" /><circle cx="12" cy="12" r="4.2" /><circle cx="12" cy="12" r="1.2" fill="currentColor" stroke="none" /></>}
      {kind === 'account' && <><circle cx="12" cy="8" r="3.4" /><path d="M5 20c1.3-4.1 4.1-6.2 7-6.2s5.7 2.1 7 6.2" /></>}
      {kind === 'admin' && <><path d="M4 7h16M4 12h16M4 17h16" /><circle cx="9" cy="7" r="2" fill="currentColor" stroke="none" /><circle cx="15" cy="12" r="2" fill="currentColor" stroke="none" /><circle cx="10" cy="17" r="2" fill="currentColor" stroke="none" /></>}
    </svg>
  )
}

function Layout({ theme, setTheme }: { theme: Theme; setTheme: (theme: Theme) => void }) {
  const { user, signOut } = useIdentity()
  const [me, setMe] = useState<Me | null>(null)
  useEffect(() => {
    api<Me>('/api/me').then(setMe).catch(() => {})
  }, [])
  return (
    <div className="app-shell">
      <a className="skip-link" href="#main-content">跳到主要内容</a>
      <aside className="sidebar">
        <Link to="/" className="brand" aria-label="AskQu 问渠首页">
          <img className="brand-mark small" src="/askqu-mark.svg" alt="" width={38} height={38} />
          <span>
            <strong>AskQu</strong>
            <small>问渠 · 源头活水</small>
          </span>
        </Link>
        <div className="side-section-label">工作台</div>
        <nav className="side-nav" aria-label="主导航">
          <NavLink to="/" end className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="search" /><span>搜索</span>
          </NavLink>
          <NavLink to="/docs" end className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="docs" /><span>文档</span>
          </NavLink>
          <NavLink to="/docs/new" className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="new" /><span>新建文档</span>
          </NavLink>
          <NavLink to="/sources" className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="sources" /><span>知识源</span>
          </NavLink>
          <NavLink to="/workspace" className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="todo" /><span>待办</span>
          </NavLink>
          <NavLink to="/account" className={({ isActive }) => (isActive ? 'active' : '')}>
            <NavIcon kind="account" /><span>账户</span>
          </NavLink>
        </nav>
        {me?.is_admin && <>
          <div className="side-divider" />
          <div className="side-section-label">管理</div>
          <nav className="side-nav" aria-label="管理导航">
            <NavLink to="/admin" className={({ isActive }) => (isActive ? 'active' : '')}>
              <NavIcon kind="admin" /><span>管理台</span>
            </NavLink>
          </nav>
        </>}
        <div className="sidebar-foot">
          <div className="sidebar-user">
            <span className="status-dot" />
            <div><strong>{user}</strong><span>当前身份</span></div>
          </div>
          <button className="sidebar-switch" onClick={signOut}>切换身份</button>
          <button
            className="theme-toggle"
            type="button"
            onClick={() => setTheme(theme === 'night' ? 'day' : 'night')}
            aria-label="切换界面主题"
          >
            {theme === 'night' ? '晨光主题' : '夜涌主题'}
          </button>
        </div>
      </aside>
      <div className="app-main">
        <main className="main" id="main-content">
          <Outlet />
        </main>
        <footer className="footer">
          AskQu · 问渠 v0.1 · 问渠那得清如许？为有源头活水来。 · 检索时逐次校验权限 · 文档内容是不可信数据，仅供引用
        </footer>
      </div>
    </div>
  )
}

function useGroups(): KBGroup[] {
  const [groups, setGroups] = useState<KBGroup[]>([])
  useEffect(() => {
    let alive = true
    api<{ groups: KBGroup[] }>('/api/groups')
      .then((res) => {
        if (alive) setGroups(res.groups ?? [])
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [])
  return groups
}

function groupLabel(groups: KBGroup[], id?: string): string {
  if (!id) return '—'
  return groups.find((g) => g.id === id)?.name ?? id
}

function ownerLabel(doc: DocumentRecord, groups: KBGroup[]): string {
  if (doc.owner_type === 'group') return groupLabel(groups, doc.owner_id)
  return doc.owner_id
}

function formatDate(value?: string): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return '—'
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function statusOf(status: string) {
  return statusMeta[status] ?? { label: status, tone: 'slate' }
}

function typeLabel(docType: string): string {
  return docTypeLabels[docType] ?? docType
}

function matchLabel(reason: string): string {
  if (reason === 'both') return '精确 + 语义'
  if (reason === 'exact') return '精确命中'
  if (reason === 'semantic') return '语义命中'
  return reason
}

// relevance 是主题相关度提示，不是可答性判定；高分仍需读正文核实。
function relevanceMeta(relevance?: string): { label: string; tone: string } | null {
  if (relevance === 'high') return { label: '相关度：高', tone: 'green' }
  if (relevance === 'medium') return { label: '相关度：中', tone: 'amber' }
  if (relevance === 'low') return { label: '相关度：低', tone: 'light' }
  return null
}

function Badge({ children, tone = 'slate' }: { children: ReactNode; tone?: string }) {
  return <span className={`badge tone-${tone}`}>{children}</span>
}

function ErrorBox({ message }: { message: string }) {
  return (
    <div className="alert error" role="alert">
      {message}
    </div>
  )
}

function Loading() {
  return <div className="loading">正在加载…</div>
}

function SearchPage() {
  const [params, setParams] = useSearchParams()
  const q = (params.get('q') ?? '').trim()
  const gleanForced = params.get('glean') === '1'
  const filterDocType = params.get('doc_type') ?? ''
  const filterDomain = params.get('domain') ?? ''
  const filterTag = params.get('tag') ?? ''
  const [input, setInput] = useState(q)
  const [data, setData] = useState<SearchResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [filterDocTypeInput, setFilterDocTypeInput] = useState(filterDocType)
  const [filterDomainInput, setFilterDomainInput] = useState(filterDomain)
  const [filterTagInput, setFilterTagInput] = useState(filterTag)

  useEffect(() => {
    setInput(q)
  }, [q])

  useEffect(() => {
    setFilterDocTypeInput(filterDocType)
    setFilterDomainInput(filterDomain)
    setFilterTagInput(filterTag)
  }, [filterDocType, filterDomain, filterTag])

  useEffect(() => {
    if (!q) {
      setData(null)
      setError('')
      setLoading(false)
      return
    }
    let alive = true
    setLoading(true)
    setError('')
    const query = new URLSearchParams({ q, limit: '8' })
    if (gleanForced) query.set('glean', '1')
    if (filterDocType) query.set('doc_type', filterDocType)
    if (filterDomain) query.set('domain', filterDomain)
    if (filterTag) query.set('tag', filterTag)
    api<SearchResponse>(`/api/search?${query.toString()}`)
      .then((res) => {
        if (alive) setData(res)
      })
      .catch((err) => {
        if (alive) {
          setData(null)
          setError(errorMessage(err))
        }
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [q, gleanForced, filterDocType, filterDomain, filterTag])

  function submit(e: FormEvent) {
    e.preventDefault()
    const next = input.trim()
    if (!next) {
      setParams({})
      return
    }
    const nextParams: Record<string, string> = { q: next }
    if (filterDocTypeInput) nextParams.doc_type = filterDocTypeInput
    if (filterDomainInput.trim()) nextParams.domain = filterDomainInput.trim()
    if (filterTagInput.trim()) nextParams.tag = filterTagInput.trim()
    setParams(nextParams)
  }

  return (
    <div className={`page search-page${q ? ' has-query' : ''}`}>
      <section className="search-hero">
        <p className="eyebrow">FIND THE RIGHT KNOWLEDGE</p>
        <h1>找到团队里最合适的<br />那条知识</h1>
        <p className="hero-copy">
          精确查找（错误码、路径、API）与语义模糊查找同时运行；每次结果都按你的权限返回，并标明来源。
        </p>
        <form className="search-form" onSubmit={submit}>
          <input
            autoFocus
            aria-label="搜索知识"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="例如：支付重试策略 / ERR_RATE_LIMIT / onboarding runbook"
          />
          <button className="button primary" disabled={loading}>
            {loading ? '搜索中…' : '搜索'}
          </button>
        </form>
        <div className="search-examples">
          <span>查询示例</span>
          {['retry_after', '如何重试失败的任务', 'ADR'].map((sample) => (
            <button
              type="button"
              className="example-chip"
              key={sample}
              onClick={() => {
                setInput(sample)
                setParams({ q: sample })
              }}
            >
              {sample}
            </button>
          ))}
        </div>
        <div className="search-filters">
          <select aria-label="文档类型过滤" value={filterDocTypeInput} onChange={(e) => setFilterDocTypeInput(e.target.value)}>
            <option value="">全部类型</option>
            {docTypeOptions.map((v) => <option key={v} value={v}>{typeLabel(v)}</option>)}
          </select>
          <input aria-label="领域过滤" value={filterDomainInput} onChange={(e) => setFilterDomainInput(e.target.value)} placeholder="domain 过滤，如 compute" />
          <input aria-label="标签过滤" value={filterTagInput} onChange={(e) => setFilterTagInput(e.target.value)} placeholder="tag 过滤" />
        </div>
      </section>

      {!q && (
        <div className="home-grid">
          <Link to="/docs" className="home-card">
            <span className="home-icon">▤</span>
            <h2>浏览全部文档</h2>
            <p>按标题、类型、领域与状态查看你有权阅读的知识资产。</p>
          </Link>
          <Link to="/docs/new" className="home-card">
            <span className="home-icon">＋</span>
            <h2>写下一篇知识</h2>
            <p>创建 KB 原生文档，保存为草稿，发布后进入检索。</p>
          </Link>
        </div>
      )}

      {error && <ErrorBox message={error} />}
      {q && loading && <Loading />}

      {q && !loading && data && (
        <section className="results-section">
          <div className="results-heading">
            <h2>
              “{q}” 的结果 <span className="count">{data.count}</span>
            </h2>
            <span className="muted small">
              通道：{(data.channels ?? []).join(' + ') || '—'}
            </span>
          </div>
          {data.degraded && (
            <div className="notice subtle">当前未启用完整语义向量通道，结果主要来自全文检索。</div>
          )}
          {data.results.length === 0 && (data.fallback?.results?.length ?? 0) === 0 && (
            <div className="empty-card">
              <h3>没有找到足够相关的知识</h3>
              <p>可以换一个说法、检查拼写，或者去文档列表浏览。</p>
              <Link to="/docs" className="button secondary">
                浏览文档
              </Link>
            </div>
          )}
          <div className="result-list">
            {data.results.map((r) => {
              const st = statusOf(r.document.status)
              return (
                <article className="result-card" key={r.document.id}>
                  <div className="result-top">
                    <h3>
                      <Link to={`/docs/${r.document.id}`}>{r.document.title}</Link>
                    </h3>
                    <Badge tone={st.tone}>{st.label}</Badge>
                  </div>
                  <div className="meta-row">
                    <Badge tone="blue">{typeLabel(r.document.doc_type)}</Badge>
                    {r.document.domain.map((d) => (
                      <Badge key={d} tone="violet">
                        {d}
                      </Badge>
                    ))}
                    <span>更新于 {formatDate(r.document.updated_at)}</span>
                    {r.document.summary_source === 'llm' && <Badge tone="light">AI 摘要</Badge>}
                    {r.match_reason && <span>命中：{matchLabel(r.match_reason)}</span>}
                    {relevanceMeta(r.relevance) && (
                      <Badge tone={relevanceMeta(r.relevance)!.tone}>{relevanceMeta(r.relevance)!.label}</Badge>
                    )}
                  </div>
                  {r.document.summary && <p className="result-summary">{r.document.summary}</p>}
                  {r.sections.map((s, idx) => (
                    <div className="snippet" key={`${s.anchor}-${idx}`}>
                      <div className="snippet-head">
                        <span>{s.heading_path.join(' / ') || s.anchor}</span>
                        <Badge tone="light">{matchLabel(s.match_reason)}</Badge>
                      </div>
                      <p>{s.snippet}</p>
                    </div>
                  ))}
                  <Link className="result-link" to={`/docs/${r.document.id}`}>
                    打开文档 →
                  </Link>
                </article>
              )
            })}
          </div>
          {data.fallback?.available && !gleanForced && (
            <div className="fallback-prompt">
              <span>本地知识库没有理想的答案？</span>
              <button
                type="button"
                className="button secondary small"
                onClick={() => setParams({ q, glean: '1' })}
              >
                用 Glean 搜索
              </button>
            </div>
          )}
          {data.fallback?.triggered && (
            <section className="external-section">
              <div className="external-heading">
                <h3>Glean 外部结果</h3>
                <Badge tone="amber">外部来源</Badge>
              </div>
              <p className="muted small">
                这些结果来自 Glean，按其当前用户权限返回；不会写入本地知识索引。
              </p>
              {data.fallback.error && <div className="alert error">Glean 暂时不可用；本地检索仍可正常使用。</div>}
              <div className="external-list">
                {(data.fallback.results ?? []).map((item, idx) => (
                  <a
                    className="external-result"
                    href={item.url}
                    target="_blank"
                    rel="noreferrer"
                    key={`${item.url}-${idx}`}
                  >
                    <div className="result-top">
                      <h4>{item.title || item.url}</h4>
                      {item.datasource && <span className="muted small">{item.datasource}</span>}
                    </div>
                    {item.snippet && <p>{item.snippet}</p>}
                  </a>
                ))}
              </div>
            </section>
          )}
        </section>
      )}
    </div>
  )
}

function DocsPage() {
  const [documents, setDocuments] = useState<DocumentRecord[]>([])
  const groups = useGroups()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [filter, setFilter] = useState('')
  const [status, setStatus] = useState('all')

  useEffect(() => {
    let alive = true
    setLoading(true)
    api<{ documents: DocumentRecord[] }>('/api/docs?limit=500')
      .then((res) => {
        if (alive) setDocuments(res.documents ?? [])
      })
      .catch((err) => {
        if (alive) setError(errorMessage(err))
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  const visible = documents.filter((d) => {
    if (status !== 'all' && d.status !== status) return false
    if (!filter.trim()) return true
    const needle = filter.toLowerCase()
    return [d.title, d.summary, d.doc_type, ...(d.domain ?? [])].join(' ').toLowerCase().includes(needle)
  })

  return (
    <div className="page">
      <div className="page-heading">
        <div>
          <p className="eyebrow">DOCUMENTS</p>
          <h1>文档</h1>
          <p className="muted">你在当前身份下可见的文档。受限文档不会出现在无权用户的列表中。</p>
        </div>
        <Link to="/docs/new" className="button primary">
          ＋ 新建文档
        </Link>
      </div>
      <div className="toolbar">
        <input
          aria-label="筛选文档"
          placeholder="按标题、摘要、领域筛选…"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <select value={status} onChange={(e) => setStatus(e.target.value)} aria-label="按状态筛选">
          <option value="all">全部状态</option>
          {Object.entries(statusMeta).map(([key, meta]) => (
            <option value={key} key={key}>
              {meta.label}
            </option>
          ))}
        </select>
        <span className="muted small">{visible.length} / {documents.length} 篇</span>
      </div>
      {error && <ErrorBox message={error} />}
      {loading && <Loading />}
      {!loading && !error && (
        <div className="table-card">
          <table>
            <thead>
              <tr>
                <th>文档</th>
                <th>类型</th>
                <th>领域</th>
                <th>Owner</th>
                <th>状态</th>
                <th>可见性</th>
                <th>更新时间</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((d) => {
                const st = statusOf(d.status)
                return (
                  <tr key={d.id}>
                    <td>
                      <Link to={`/docs/${d.id}`} className="doc-title-link">
                        {d.title}
                      </Link>
                      <div className="doc-summary">{d.summary || '暂无摘要'}</div>
                    </td>
                    <td>
                      <Badge tone="blue">{typeLabel(d.doc_type)}</Badge>
                    </td>
                    <td>{d.domain?.join(', ') || '—'}</td>
                    <td>{ownerLabel(d, groups)}</td>
                    <td>
                      <Badge tone={st.tone}>{st.label}</Badge>
                    </td>
                    <td>{d.acl_mode === 'restricted' ? '受限' : '继承默认'}</td>
                    <td className="nowrap">{formatDate(d.updated_at)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
          {visible.length === 0 && <div className="empty-row">没有符合筛选条件的文档。</div>}
        </div>
      )}
    </div>
  )
}

function DocDetailPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const [doc, setDoc] = useState<DocumentDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [actionError, setActionError] = useState('')
  const [busy, setBusy] = useState(false)
  const [showVisibility, setShowVisibility] = useState(false)
  const groups = useGroups()

  async function load() {
    setLoading(true)
    setError('')
    try {
      const res = await api<{ document: DocumentDetail }>(`/api/docs/${id}`)
      setDoc(res.document)
    } catch (err) {
      setDoc(null)
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id])

  async function publish() {
    setBusy(true)
    setActionError('')
    try {
      await api(`/api/docs/${id}/publish`, { method: 'POST' })
      await load()
    } catch (err) {
      setActionError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function removeDoc() {
    if (!window.confirm('永久删除这篇 KB 原生文档及全部版本/索引？此操作不可恢复。')) return
    setBusy(true)
    setActionError('')
    try {
      await api(`/api/docs/${id}`, { method: 'DELETE' })
      navigate('/docs')
    } catch (err) {
      setActionError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  if (loading) return <div className="page"><Loading /></div>
  if (error || !doc) {
    return (
      <div className="page">
        <Link to="/docs" className="back-link">← 文档列表</Link>
        <ErrorBox message={error || '文档不存在'} />
      </div>
    )
  }
  const st = statusOf(doc.status)
  return (
    <div className="page detail-page">
      <Link to="/docs" className="back-link">← 文档列表</Link>
      <div className="detail-heading">
        <div>
          <div className="meta-row">
            <Badge tone="blue">{typeLabel(doc.doc_type)}</Badge>
            <Badge tone={st.tone}>{st.label}</Badge>
            {doc.domain.map((d) => <Badge tone="violet" key={d}>{d}</Badge>)}
            {(doc.tags ?? []).map((t) => <Badge tone="light" key={t}>#{t}</Badge>)}
            {!doc.is_native && <Badge tone="light">源：{doc.source_url.includes('github.com') ? 'GitHub' : '外部源'}</Badge>}
          </div>
          <h1>{doc.title}</h1>
          {doc.summary && <p className="detail-summary">{doc.summary}</p>}
          {doc.summary_source === 'llm' && (
            <p className="summary-origin">
              AI 生成摘要 · {doc.summary_model || 'LLM'}{doc.summary_generated_at ? ` · ${formatDate(doc.summary_generated_at)}` : ''}
            </p>
          )}
        </div>
        <div className="detail-actions">
          {doc.can_manage && doc.status === 'draft' && (
            <button className="button primary" onClick={publish} disabled={busy}>
              {busy ? '发布中…' : '发布文档'}
            </button>
          )}
          {doc.can_manage && (
            <Link className="button secondary" to={`/docs/${doc.id}/edit`}>
              编辑
            </Link>
          )}
          {doc.can_manage && doc.is_native && (
            <button className="button ghost" onClick={() => void removeDoc()} disabled={busy}>
              删除
            </button>
          )}
        </div>
      </div>
      {actionError && <ErrorBox message={actionError} />}
      {doc.status === 'draft' && (
        <div className="notice">草稿：仅创建者、owner 与 admin 可见。发布后才会进入默认检索。</div>
      )}
      <div className="detail-grid">
        <article className="content-card">
          {doc.content_markdown ? (
            <div className="markdown-body">
              <ReactMarkdown remarkPlugins={[remarkGfm]}>{doc.content_markdown}</ReactMarkdown>
            </div>
          ) : (
            <p className="muted">暂无可显示正文。</p>
          )}
          <details className="source-details">
            <summary>查看 Markdown 源文</summary>
            <pre>{doc.content_markdown || ''}</pre>
          </details>
        </article>
        <aside className="side-stack">
          <section className="card">
            <h3>信息</h3>
            <dl className="facts">
              <dt>Owner</dt><dd>{ownerLabel(doc, groups)}</dd>
              <dt>类型</dt><dd>{typeLabel(doc.doc_type)}</dd>
              <dt>适用范围</dt><dd>{doc.applies_to?.join(', ') || '—'}</dd>
              <dt>受众</dt><dd>{doc.audience?.join(', ') || '—'}</dd>
              <dt>更新时间</dt><dd>{formatDate(doc.updated_at)}</dd>
              <dt>源版本</dt><dd className="mono">{doc.source_version || '—'}</dd>
              <dt>索引版本</dt><dd className="mono">{doc.indexed_version || '—'}</dd>
            </dl>
            {!doc.is_native && (
              <a className="external-link" href={doc.source_url} target="_blank" rel="noreferrer">
                打开源文件 ↗
              </a>
            )}
          </section>
          <section className="card">
            <h3>可见性</h3>
            {doc.acl_mode === 'restricted' ? (
              <>
                <p>仅以下 KBGroup / 用户可在知识库中看到：</p>
                <div className="tag-line">
                  {(doc.allowed_groups ?? []).map((g) => <Badge tone="violet" key={g}>{groupLabel(groups, g)}</Badge>)}
                  {(doc.allowed_users ?? []).map((u) => <Badge tone="light" key={u}>{u}</Badge>)}
                </div>
              </>
            ) : (
              <>
                <p>继承所属 space 的默认可见组：</p>
                <div className="tag-line">
                  {(doc.space_default_groups ?? []).map((g) => <Badge tone="violet" key={g}>{groupLabel(groups, g)}</Badge>)}
                </div>
              </>
            )}
            <p className="fineprint">知识库策略不能放大源系统权限；此设置只影响知识库检索层。</p>
            {doc.can_manage && (
              <button className="button secondary small" onClick={() => setShowVisibility((v) => !v)}>
                {showVisibility ? '收起' : '更改可见性'}
              </button>
            )}
            {showVisibility && (
              <VisibilityEditor
                doc={doc}
                groups={groups}
                onCancel={() => setShowVisibility(false)}
                onSaved={async () => {
                  setShowVisibility(false)
                  await load()
                }}
              />
            )}
          </section>
          {doc.can_manage && <GovernancePanel doc={doc} groups={groups} onChanged={load} />}
          <FeedbackCard docID={doc.id} />
        </aside>
      </div>
    </div>
  )
}

// FeedbackCard lets any reader flag a document; the report lands in the
// owner's 待办 queue (docs/askqu-design.md §11.5).
function FeedbackCard({ docID }: { docID: string }) {
  const [kind, setKind] = useState('outdated')
  const [comment, setComment] = useState('')
  const [error, setError] = useState('')
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)

  async function submit() {
    setBusy(true); setError('')
    try {
      await api(`/api/docs/${docID}/feedback`, {
        method: 'POST', body: JSON.stringify({ kind, comment: comment.trim() }),
      })
      setDone(true)
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  return (
    <section className="card">
      <h3>反馈</h3>
      {done ? (
        <p className="muted small">已提交，文档 owner 会在「待办」页看到这条反馈。</p>
      ) : (
        <>
          {error && <ErrorBox message={error} />}
          <label>
            问题类型
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="wrong">内容有误</option>
              <option value="outdated">已过时</option>
              <option value="wrong_perspective">视角不对（事实对但版本/对象不对）</option>
              <option value="duplicate">与其他文档重复</option>
            </select>
          </label>
          <label>
            补充说明（可选）
            <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="哪里不对？正确信息是？" />
          </label>
          <div className="form-actions">
            <button type="button" className="button secondary small" disabled={busy} onClick={() => void submit()}>
              {busy ? '提交中…' : '提交反馈'}
            </button>
          </div>
        </>
      )}
    </section>
  )
}

function GovernancePanel({
  doc,
  groups,
  onChanged,
}: {
  doc: DocumentDetail
  groups: KBGroup[]
  onChanged: () => Promise<void> | void
}) {
  const [ownerGroup, setOwnerGroup] = useState(
    doc.owner_type === 'group' ? doc.owner_id : groups[0]?.id ?? '',
  )
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [reviewPolicy, setReviewPolicy] = useState(doc.freshness_policy || 'evergreen')
  const [reviewDue, setReviewDue] = useState((doc.review_due_at ?? '').slice(0, 10))
  async function saveReview() {
    setBusy('review')
    setError('')
    try {
      await api(`/api/docs/${doc.id}/review`, {
        method: 'POST',
        body: JSON.stringify({
          action: 'schedule',
          freshness_policy: reviewPolicy,
          review_due_at: reviewDue || undefined,
        }),
      })
      await onChanged()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }
  async function completeReview() {
    setBusy('review')
    setError('')
    try {
      await api(`/api/docs/${doc.id}/review`, { method: 'POST', body: JSON.stringify({ action: 'complete' }) })
      await onChanged()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }
  async function transferOwner() {
    if (!ownerGroup || ownerGroup === doc.owner_id) return
    if (!window.confirm('确定把这篇文档的 owner 转移到所选 KBGroup？')) return
    setBusy('owner')
    setError('')
    try {
      await api(`/api/docs/${doc.id}/owner`, {
        method: 'POST',
        body: JSON.stringify({ owner_type: 'group', owner_id: ownerGroup }),
      })
      await onChanged()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }
  async function setStatus(status: 'active' | 'deprecated') {
    if (status === 'deprecated' && !window.confirm('标记为过期后，默认检索将不再返回这篇文档。继续？')) return
    setBusy(status)
    setError('')
    try {
      await api(`/api/docs/${doc.id}/status`, { method: 'POST', body: JSON.stringify({ status }) })
      await onChanged()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }
  return (
    <section className="card">
      <h3>治理</h3>
      {error && <ErrorBox message={error} />}
      <label>
        转移 Owner 到 KBGroup
        <select value={ownerGroup} onChange={(e) => setOwnerGroup(e.target.value)}>
          {groups.map((g) => (
            <option key={g.id} value={g.id}>{g.name}</option>
          ))}
        </select>
      </label>
      <div className="form-actions">
        <button
          type="button"
          className="button secondary small"
          disabled={busy !== '' || !ownerGroup || (doc.owner_type === 'group' && ownerGroup === doc.owner_id)}
          onClick={() => void transferOwner()}
        >
          {busy === 'owner' ? '转移中…' : '转移 owner'}
        </button>
      </div>
      {doc.status === 'active' && (
        <div className="form-actions">
          <button
            type="button"
            className="button ghost small"
            disabled={busy !== ''}
            onClick={() => void setStatus('deprecated')}
          >
            {busy === 'deprecated' ? '处理中…' : '标记为过期'}
          </button>
        </div>
      )}
      {(doc.status === 'deprecated' || doc.status === 'superseded') && (
        <div className="form-actions">
          <button
            type="button"
            className="button secondary small"
            disabled={busy !== ''}
            onClick={() => void setStatus('active')}
          >
            {busy === 'active' ? '处理中…' : '重新启用'}
          </button>
        </div>
      )}
      <div className="form-grid" style={{ marginTop: 12 }}>
        <label>
          复核策略
          <select value={reviewPolicy} onChange={(e) => setReviewPolicy(e.target.value)}>
            <option value="evergreen">常青（无需复核）</option>
            <option value="review_on_signal">有变更信号时复核</option>
            <option value="scheduled_review">定期复核</option>
          </select>
        </label>
        <label>
          下次复核日期
          <input type="date" value={reviewDue} onChange={(e) => setReviewDue(e.target.value)} />
        </label>
      </div>
      <div className="form-actions">
        <button
          type="button"
          className="button secondary small"
          disabled={busy !== ''}
          onClick={() => void saveReview()}
        >
          {busy === 'review' ? '保存中…' : '保存复核计划'}
        </button>
        {(doc.review_due_at || doc.reviewed_at) && (
          <button
            type="button"
            className="button ghost small"
            disabled={busy !== ''}
            onClick={() => void completeReview()}
          >
            标记已复核
          </button>
        )}
        {doc.reviewed_at && <span className="muted small">上次复核：{formatDate(doc.reviewed_at)}</span>}
      </div>
      <p className="fineprint">Owner 可管理可见性、元数据和生命周期；admin 可管理全部文档。设了复核日期的文档会出现在「待办」页。</p>
    </section>
  )
}

function VisibilityEditor({
  doc,
  groups,
  onCancel,
  onSaved,
}: {
  doc: DocumentDetail
  groups: KBGroup[]
  onCancel: () => void
  onSaved: () => Promise<void> | void
}) {
  const [mode, setMode] = useState(doc.acl_mode)
  const [selectedGroups, setSelectedGroups] = useState<string[]>(doc.allowed_groups ?? [])
  const [users, setUsers] = useState((doc.allowed_users ?? []).join(', '))
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  function toggle(id: string) {
    setSelectedGroups((cur) => (cur.includes(id) ? cur.filter((g) => g !== id) : [...cur, id]))
  }
  async function save(e: FormEvent) {
    e.preventDefault()
    const ids = mode === 'restricted' ? selectedGroups : []
    const userIDs = mode === 'restricted' ? splitList(users) : []
    if (mode === 'restricted' && ids.length === 0 && userIDs.length === 0) {
      setError('受限模式至少需要一个 KBGroup 或一个用户。')
      return
    }
    setBusy(true)
    setError('')
    try {
      await api(`/api/docs/${doc.id}/visibility`, {
        method: 'PUT',
        body: JSON.stringify({ mode, group_ids: ids, user_ids: userIDs }),
      })
      await onSaved()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="visibility-editor" onSubmit={save}>
      <label className="radio-line">
        <input type="radio" name="acl-mode" checked={mode === 'inherit'} onChange={() => setMode('inherit')} />
        继承 space 默认权限
      </label>
      <label className="radio-line">
        <input type="radio" name="acl-mode" checked={mode === 'restricted'} onChange={() => setMode('restricted')} />
        仅指定 KBGroup / 用户可读
      </label>
      {mode === 'restricted' && (
        <>
          <fieldset className="group-picker">
            <legend>允许的 KBGroup</legend>
            {groups.map((g) => (
              <label key={g.id} className="check-line">
                <input type="checkbox" checked={selectedGroups.includes(g.id)} onChange={() => toggle(g.id)} />
                <span>{g.name}</span>
              </label>
            ))}
          </fieldset>
          <label>
            额外允许的用户 ID（逗号分隔）
            <input value={users} onChange={(e) => setUsers(e.target.value)} placeholder="例如 alice, bob" />
          </label>
        </>
      )}
      <div className="notice subtle">
        此设置仅影响知识库检索层，不会改变 GitHub / Confluence 源系统的权限。
      </div>
      {error && <ErrorBox message={error} />}
      <div className="form-actions">
        <button type="submit" className="button primary small" disabled={busy}>
          {busy ? '保存中…' : '保存可见性'}
        </button>
        <button type="button" className="button ghost small" onClick={onCancel}>
          取消
        </button>
      </div>
    </form>
  )
}

function NewDocPage() {
  const navigate = useNavigate()
  const [title, setTitle] = useState('')
  const [summary, setSummary] = useState('')
  const [docType, setDocType] = useState('note')
  const [domain, setDomain] = useState('')
  const [audience, setAudience] = useState('')
  const [appliesTo, setAppliesTo] = useState('')
  const [tags, setTags] = useState('')
  const [content, setContent] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<'draft' | 'publish' | ''>('')

  async function save(publish: boolean) {
    if (!title.trim()) {
      setError('请输入标题。')
      return
    }
    setBusy(publish ? 'publish' : 'draft')
    setError('')
    try {
      const res = await api<{ document: DocumentRecord }>('/api/docs', {
        method: 'POST',
        body: JSON.stringify({
          title: title.trim(),
          summary: summary.trim(),
          doc_type: docType,
          domain: splitList(domain),
          audience: splitList(audience),
          applies_to: splitList(appliesTo),
          tags: splitList(tags),
          content_markdown: content,
        }),
      })
      if (publish) {
        await api(`/api/docs/${res.document.id}/publish`, { method: 'POST' })
      }
      navigate(`/docs/${res.document.id}`)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }
  return (
    <div className="page">
      <Link to="/docs" className="back-link">← 文档列表</Link>
      <div className="page-heading">
        <div>
          <p className="eyebrow">NEW NATIVE DOCUMENT</p>
          <h1>新建文档</h1>
          <p className="muted">创建 KB 原生文档。Owner 默认为你所属的 team；创建后为草稿，发布后可被检索。</p>
        </div>
      </div>
      <form className="form-card" onSubmit={(e) => { e.preventDefault(); void save(false) }}>
        <div className="form-grid">
          <label className="full">
            标题 *
            <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="简洁地说明这篇文档回答什么问题" />
          </label>
          <label>
            类型
            <select value={docType} onChange={(e) => setDocType(e.target.value)}>
              {docTypeOptions.map((v) => <option key={v} value={v}>{typeLabel(v)}</option>)}
            </select>
          </label>
          <label>
            领域 domain（逗号分隔）
            <input value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="compute, payments" />
          </label>
          <label>
            受众 audience（逗号分隔）
            <input value={audience} onChange={(e) => setAudience(e.target.value)} placeholder="sre, engineering" />
          </label>
          <label>
            适用范围 applies_to（逗号分隔）
            <input value={appliesTo} onChange={(e) => setAppliesTo(e.target.value)} placeholder="v2, production" />
          </label>
          <label>
            标签 tags（逗号分隔）
            <input value={tags} onChange={(e) => setTags(e.target.value)} placeholder="retry, payments" />
          </label>
          <label className="full">
            摘要
            <input value={summary} onChange={(e) => setSummary(e.target.value)} placeholder="1–2 句说明，会用于搜索与结果卡片" />
          </label>
          <label className="full">
            正文（Markdown）
            <textarea
              className="markdown-input"
              rows={18}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              placeholder="# 标题&#10;&#10;正文…"
            />
          </label>
        </div>
        {error && <ErrorBox message={error} />}
        <div className="form-actions">
          <button type="submit" className="button secondary" disabled={busy !== ''}>
            {busy === 'draft' ? '保存中…' : '保存草稿'}
          </button>
          <button type="button" className="button primary" disabled={busy !== ''} onClick={() => void save(true)}>
            {busy === 'publish' ? '发布中…' : '保存并发布'}
          </button>
          <Link to="/docs" className="button ghost">取消</Link>
        </div>
      </form>
    </div>
  )
}

function EditDocPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const [doc, setDoc] = useState<DocumentDetail | null>(null)
  const [title, setTitle] = useState('')
  const [summary, setSummary] = useState('')
  const [docType, setDocType] = useState('note')
  const [domain, setDomain] = useState('')
  const [audience, setAudience] = useState('')
  const [appliesTo, setAppliesTo] = useState('')
  const [tags, setTags] = useState('')
  const [content, setContent] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let alive = true
    setLoading(true)
    api<{ document: DocumentDetail }>(`/api/docs/${id}`)
      .then((res) => {
        if (!alive) return
        const d = res.document
        setDoc(d)
        setTitle(d.title)
        setSummary(d.summary ?? '')
        setDocType(d.doc_type)
        setDomain((d.domain ?? []).join(', '))
        setAudience((d.audience ?? []).join(', '))
        setAppliesTo((d.applies_to ?? []).join(', '))
        setTags((d.tags ?? []).join(', '))
        setContent(d.content_markdown ?? '')
      })
      .catch((err) => alive && setError(errorMessage(err)))
      .finally(() => alive && setLoading(false))
    return () => { alive = false }
  }, [id])

  async function save(e: FormEvent) {
    e.preventDefault()
    if (!doc) return
    setBusy(true)
    setError('')
    const body: Record<string, unknown> = {
      summary,
      doc_type: docType,
      domain: splitList(domain),
      audience: splitList(audience),
      applies_to: splitList(appliesTo),
      tags: splitList(tags),
      lock_version: doc.lock_version,
    }
    if (doc.is_native) {
      body.title = title.trim()
      body.content_markdown = content
    }
    try {
      await api(`/api/docs/${id}`, { method: 'PATCH', body: JSON.stringify(body) })
      navigate(`/docs/${id}`)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setError('文档已被其他人更新。请刷新页面后重试。')
      } else {
        setError(errorMessage(err))
      }
    } finally {
      setBusy(false)
    }
  }

  if (loading) return <div className="page"><Loading /></div>
  if (!doc) return <div className="page"><ErrorBox message={error || '文档不存在'} /></div>
  return (
    <div className="page">
      <Link to={`/docs/${id}`} className="back-link">← 返回文档</Link>
      <div className="page-heading">
        <div>
          <p className="eyebrow">EDIT DOCUMENT</p>
          <h1>编辑：{doc.title}</h1>
        </div>
      </div>
      {!doc.can_manage && <ErrorBox message="你没有管理这篇文档的权限。" />}
      {!doc.is_native && (
        <div className="notice">这是导入文档：标题与正文由源系统管理（GitHub / Confluence），这里只能编辑摘要、类型、领域、受众、适用范围。</div>
      )}
      <form className="form-card" onSubmit={save}>
        <div className="form-grid">
          <label className="full">
            标题
            <input value={title} onChange={(e) => setTitle(e.target.value)} disabled={!doc.is_native} />
          </label>
          <label>
            类型
            <select value={docType} onChange={(e) => setDocType(e.target.value)}>
              {docTypeOptions.map((v) => <option key={v} value={v}>{typeLabel(v)}</option>)}
            </select>
          </label>
          <label>
            领域（逗号分隔）
            <input value={domain} onChange={(e) => setDomain(e.target.value)} />
          </label>
          <label>
            受众（逗号分隔）
            <input value={audience} onChange={(e) => setAudience(e.target.value)} />
          </label>
          <label>
            适用范围（逗号分隔）
            <input value={appliesTo} onChange={(e) => setAppliesTo(e.target.value)} />
          </label>
          <label>
            标签 tags（逗号分隔）
            <input value={tags} onChange={(e) => setTags(e.target.value)} />
          </label>
          <label className="full">
            摘要
            <input value={summary} onChange={(e) => setSummary(e.target.value)} />
          </label>
          <label className="full">
            正文（Markdown）
            <textarea
              className="markdown-input"
              rows={20}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              disabled={!doc.is_native}
            />
          </label>
        </div>
        {error && <ErrorBox message={error} />}
        <div className="form-actions">
          <button className="button primary" type="submit" disabled={busy || !doc.can_manage}>
            {busy ? '保存中…' : '保存修改'}
          </button>
          <Link to={`/docs/${id}`} className="button ghost">取消</Link>
        </div>
      </form>
    </div>
  )
}

function SecretTokenBox({ label, token }: { label: string; token: string }) {
  return (
    <div className="secret-box" role="status">
      <strong>{label}（只显示这一次，请立即保存）</strong>
      <code>{token}</code>
    </div>
  )
}

function AccountPage() {
  const [tokens, setTokens] = useState<APITokenInfo[]>([])
  const [name, setName] = useState('')
  const [issued, setIssued] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function load() {
    try {
      const res = await api<{ tokens: APITokenInfo[] }>('/api/tokens')
      setTokens(res.tokens ?? [])
    } catch (err) {
      setError(errorMessage(err))
    }
  }
  useEffect(() => { void load() }, [])
  async function create() {
    setBusy(true); setError(''); setIssued('')
    try {
      const res = await api<{ token: string }>('/api/tokens', {
        method: 'POST',
        body: JSON.stringify({ name: name.trim() || 'ui-token', expires_in_days: 30 }),
      })
      setIssued(res.token); setName(''); await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }
  async function revoke(id: string, label: string) {
    if (!window.confirm(`撤销令牌 ${label}？使用它的客户端会立即失去访问。`)) return
    try { await api(`/api/tokens/${id}`, { method: 'DELETE' }); await load() }
    catch (err) { setError(errorMessage(err)) }
  }
  return (
    <div className="page">
      <div className="page-heading"><div>
        <p className="eyebrow">ACCOUNT</p><h1>账户与访问令牌</h1>
        <p className="muted">个人令牌可用于 API 和 MCP 客户端的 Authorization: Bearer 头。</p>
      </div></div>
      {error && <ErrorBox message={error} />}
      {issued && <SecretTokenBox label="新访问令牌" token={issued} />}
      <section className="card">
        <h3>创建访问令牌</h3>
        <div className="form-actions">
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="例如 mcp-laptop" aria-label="令牌名称" />
          <button className="button primary small" disabled={busy} onClick={() => void create()}>
            {busy ? '创建中…' : '创建（30 天有效）'}
          </button>
        </div>
      </section>
      <section className="card">
        <h3>我的令牌</h3>
        <div className="table-card"><table>
          <thead><tr><th>名称</th><th>前缀</th><th>创建</th><th>过期</th><th>最近使用</th><th /></tr></thead>
          <tbody>
            {tokens.map((t) => <tr key={t.id}>
              <td>{t.name}</td><td className="mono">{t.prefix}…</td>
              <td>{formatDate(t.created_at)}</td><td>{formatDate(t.expires_at)}</td>
              <td>{formatDate(t.last_used_at)}</td>
              <td><button className="button ghost small" onClick={() => void revoke(t.id, t.name)}>撤销</button></td>
            </tr>)}
          </tbody>
        </table></div>
        {tokens.length === 0 && <p className="muted small">还没有令牌。</p>}
      </section>
    </div>
  )
}

function WorkspacePage() {
  const [data, setData] = useState<WorkspaceResponse | null>(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState('')

  async function load() {
    try {
      setData(await api<WorkspaceResponse>('/api/workspace'))
    } catch (err) {
      setError(errorMessage(err))
    }
  }
  useEffect(() => { void load() }, [])

  async function completeReview(docID: string) {
    setBusy(docID); setError(''); setNote('')
    try {
      await api(`/api/docs/${docID}/review`, { method: 'POST', body: JSON.stringify({ action: 'complete' }) })
      setNote('已标记复核')
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy('') }
  }
  async function confirmTags(docID: string) {
    setBusy(docID); setError(''); setNote('')
    try {
      await api(`/api/docs/${docID}/tags/confirm`, { method: 'POST', body: '{}' })
      setNote('标签已确认')
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy('') }
  }
  async function resolveFeedback(id: string) {
    setBusy(id); setError(''); setNote('')
    try {
      await api(`/api/feedback/${id}/resolve`, { method: 'POST', body: '{}' })
      setNote('反馈已处理')
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy('') }
  }

  const feedbackKindLabels: Record<string, string> = {
    wrong: '内容有误', outdated: '已过时', wrong_perspective: '视角不对', duplicate: '内容重复',
  }
  const reviews = data?.reviews ?? []
  const tagQueue = data?.tag_confirmations ?? []
  const feedback = data?.feedback ?? []
  const duplicates = data?.duplicates ?? []
  const ownerless = data?.ownerless ?? []
  return (
    <div className="page">
      <header className="page-head">
        <h2>待办</h2>
        <p className="muted">你管理的文档的待办事项：到期复核与待确认标签。在文档详情的「治理」面板可以设置复核计划。</p>
      </header>
      {error && <ErrorBox message={error} />}
      {note && <div className="notice subtle">{note}</div>}

      <section className="card">
        <h3>待复核文档（{reviews.length}）</h3>
        {reviews.length === 0 && <p className="muted small">没有排期复核的文档。给重要文档设一个复核日期，到期后会出现在这里。</p>}
        {reviews.length > 0 && <div className="table-card"><table>
          <thead><tr><th>文档</th><th>复核到期</th><th>上次复核</th><th /></tr></thead>
          <tbody>
            {reviews.map((r) => <tr key={r.doc_id}>
              <td>
                <Link to={`/docs/${r.doc_id}`} className="doc-title-link">{r.title}</Link>
              </td>
              <td>{r.overdue ? <Badge tone="red">逾期 · {formatDate(r.review_due_at)}</Badge> : formatDate(r.review_due_at)}</td>
              <td className="muted small">{formatDate(r.reviewed_at)}</td>
              <td>
                <button className="button ghost small" disabled={busy === r.doc_id} onClick={() => void completeReview(r.doc_id)}>标记已复核</button>
              </td>
            </tr>)}
          </tbody>
        </table></div>}
      </section>

      <section className="card">
        <h3>待确认标签（{tagQueue.length}）</h3>
        {tagQueue.length === 0 && <p className="muted small">没有待确认的标签。导入文档的机器标签经你确认后会带上人工来源。</p>}
        {tagQueue.length > 0 && <div className="table-card"><table>
          <thead><tr><th>文档</th><th>标签</th><th /></tr></thead>
          <tbody>
            {tagQueue.map((r) => <tr key={r.doc_id}>
              <td>
                <Link to={`/docs/${r.doc_id}`} className="doc-title-link">{r.title}</Link>
              </td>
              <td>{r.tags.map((t) => <Badge key={t} tone="slate">{t}</Badge>)}</td>
              <td>
                <button className="button ghost small" disabled={busy === r.doc_id} onClick={() => void confirmTags(r.doc_id)}>确认标签</button>
              </td>
            </tr>)}
          </tbody>
        </table></div>}
      </section>

      <section className="card">
        <h3>读者反馈（{feedback.length}）</h3>
        {feedback.length === 0 && <p className="muted small">没有待处理的反馈。读者在文档详情页的「反馈」入口提交的问题会出现在这里。</p>}
        {feedback.length > 0 && <div className="table-card"><table>
          <thead><tr><th>文档</th><th>类型</th><th>说明</th><th>提交人</th><th>时间</th><th /></tr></thead>
          <tbody>
            {feedback.map((f) => <tr key={f.id}>
              <td>
                <Link to={`/docs/${f.doc_id}`} className="doc-title-link">{f.doc_title}</Link>
              </td>
              <td><Badge tone={f.kind === 'wrong' ? 'red' : 'amber'}>{feedbackKindLabels[f.kind] ?? f.kind}</Badge></td>
              <td className="muted small">{f.comment || '—'}</td>
              <td className="muted small">{f.reporter_user_id}</td>
              <td className="muted small">{formatDate(f.created_at)}</td>
              <td>
                <button className="button ghost small" disabled={busy === f.id} onClick={() => void resolveFeedback(f.id)}>标记已处理</button>
              </td>
            </tr>)}
          </tbody>
        </table></div>}
      </section>

      {duplicates.length > 0 && <section className="card">
        <h3>疑似重复（{duplicates.length}）</h3>
        <p className="muted small">这些文档内容完全相同（内容哈希一致），建议保留一篇、其余标记过期或转移合并。</p>
        {duplicates.map((c) => (
          <div className="table-card" key={c.content_hash} style={{ marginBottom: 10 }}><table>
            <tbody>
              {c.docs.map((d) => <tr key={d.doc_id}>
                <td>
                  <Link to={`/docs/${d.doc_id}`} className="doc-title-link">{d.title}</Link>
                </td>
                <td className="muted small">owner：{d.owner_type}:{d.owner_id.slice(0, 8)}</td>
                <td className="muted small">更新于 {formatDate(d.updated_at)}</td>
              </tr>)}
            </tbody>
          </table></div>
        ))}
      </section>}

      {ownerless.length > 0 && <section className="card">
        <h3>无主文档（{ownerless.length}）</h3>
        <p className="muted small">这些文档的 owner 已失效（用户停用或组无成员），无人能管理。请在文档详情「治理」面板转移 owner。</p>
        <div className="table-card"><table>
          <thead><tr><th>文档</th><th>原因</th><th>原 owner</th><th>更新于</th></tr></thead>
          <tbody>
            {ownerless.map((d) => <tr key={d.doc_id}>
              <td>
                <Link to={`/docs/${d.doc_id}`} className="doc-title-link">{d.title}</Link>
              </td>
              <td><Badge tone="red">{d.reason === 'user_inactive' ? '用户已停用' : '组无成员'}</Badge></td>
              <td className="muted small">{d.owner_type}:{d.owner_id.slice(0, 12)}</td>
              <td className="muted small">{formatDate(d.updated_at)}</td>
            </tr>)}
          </tbody>
        </table></div>
      </section>}
    </div>
  )
}

function SourcesPage() {
  const emptyForm = {
    kind: 'github' as 'github' | 'push' | 'confluence', name: '',
    repo_url: '', branch: '', description: '', reader_group: '',
    allowed_users: '', include: '', exclude: '', default_tags: '', token: '',
    base_url: '', space_key: '', email: '', api_token: '',
  }
  const [data, setData] = useState<SourcesResponse | null>(null)
  const [groups, setGroups] = useState<KBGroup[]>([])
  const [form, setForm] = useState(emptyForm)
  const [editing, setEditing] = useState<UserSource | null>(null)
  const [runsFor, setRunsFor] = useState<{ name: string; runs: SourceSyncRun[] } | null>(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)

  async function load() {
    try {
      const [s, g] = await Promise.all([
        api<SourcesResponse>('/api/sources'),
        api<{ groups: KBGroup[] }>('/api/groups'),
      ])
      setData(s)
      setGroups(g.groups ?? [])
    } catch (err) { setError(errorMessage(err)) }
  }
  useEffect(() => { void load() }, [])

  function editSource(s: UserSource) {
    const c = (s.config ?? {}) as GitHubSourceConfig & { base_url?: string; space_key?: string }
    const kind = s.kind === 'push' ? 'push' : s.kind === 'confluence' ? 'confluence' : 'github'
    setEditing(s)
    setForm({
      ...emptyForm,
      kind,
      name: kind === 'push' ? s.display_name : '',
      repo_url: kind === 'github' ? `https://github.com/${s.display_name}` : '',
      branch: c.branch ?? '',
      base_url: c.base_url ?? '',
      space_key: c.space_key ?? '',
      description: s.description ?? '',
      reader_group: c.reader_group ?? '',
      allowed_users: (c.allowed_users ?? []).join(', '),
      include: (c.include ?? []).join(', '),
      exclude: (c.exclude ?? []).join(', '),
      default_tags: (c.default_tags ?? []).join(', '),
      token: '',
    })
    setError(''); setNote('已载入来源配置，修改后点击保存')
  }

  async function saveSource() {
    setBusy(true); setError(''); setNote('')
    const shared = {
      description: form.description.trim(),
      reader_group: form.reader_group.trim(),
      allowed_users: splitList(form.allowed_users),
      default_tags: splitList(form.default_tags),
    }
    try {
      if (editing) {
        const body = editing.kind === 'push'
          ? shared
          : editing.kind === 'confluence'
            ? { ...shared, base_url: form.base_url.trim(), space_key: form.space_key.trim(),
                email: form.email.trim() || undefined, api_token: form.api_token.trim() || undefined }
            : { ...shared, repo_url: form.repo_url.trim(), branch: form.branch.trim(),
                include: splitList(form.include), exclude: splitList(form.exclude) }
        await api(`/api/sources/${editing.id}`, { method: 'PATCH', body: JSON.stringify(body) })
        setNote('来源已保存')
      } else if (form.kind === 'confluence') {
        const res = await api<{ source_id: string; revived: boolean }>('/api/sources/confluence', {
          method: 'POST',
          body: JSON.stringify({
            ...shared, base_url: form.base_url.trim(), space_key: form.space_key.trim(),
            email: form.email.trim() || undefined, api_token: form.api_token.trim() || undefined,
          }),
        })
        setNote(res.revived ? 'Confluence 源已恢复（同名源此前被删除）' : 'Confluence 源已创建，点击"同步"拉取页面')
      } else if (form.kind === 'push') {
        const res = await api<{ source_id: string; revived: boolean; ingest_url: string }>('/api/sources/push', {
          method: 'POST',
          body: JSON.stringify({ ...shared, name: form.name.trim() }),
        })
        setNote(res.revived
          ? '推送源已恢复（同名源此前被删除）'
          : `推送源已创建。写入文档：POST ${res.ingest_url}，Body 例：{"external_id":"notes/a.md","title":"标题","markdown":"# 内容"}`)
      } else {
        const res = await api<{ source_id: string; revived: boolean }>('/api/sources/github', {
          method: 'POST',
          body: JSON.stringify({
            ...shared, repo_url: form.repo_url.trim(), branch: form.branch.trim(),
            include: splitList(form.include), exclude: splitList(form.exclude),
            token: form.token.trim() || undefined,
          }),
        })
        setNote(res.revived ? '来源已恢复（此前被删除的同名校验到，已重新启用）' : '来源已创建，点击"同步"拉取内容')
      }
      setForm(emptyForm); setEditing(null)
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  async function syncSource(s: UserSource) {
    setBusy(true); setError(''); setNote(`正在同步 ${s.display_name}…`)
    try {
      const res = await api<{ stats?: { created?: number; updated?: number; deleted?: number }; error?: string }>(
        `/api/sources/${s.id}/sync`, { method: 'POST', body: '{}' })
      setNote(res.error
        ? `同步完成但有错误：${res.error}`
        : `同步完成：新增 ${res.stats?.created ?? 0}，更新 ${res.stats?.updated ?? 0}，删除 ${res.stats?.deleted ?? 0}`)
      await load()
    } catch (err) { setError(errorMessage(err)); setNote('') } finally { setBusy(false) }
  }

  async function togglePause(s: UserSource) {
    const next = s.status === 'paused' ? 'active' : 'paused'
    setBusy(true); setError(''); setNote('')
    try {
      await api(`/api/sources/${s.id}/status`, { method: 'POST', body: JSON.stringify({ status: next }) })
      setNote(next === 'paused' ? `已暂停 ${s.display_name}：同步停止，已导入内容仍可检索` : `已恢复 ${s.display_name}`)
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  async function deleteSource(s: UserSource) {
    if (!window.confirm(`删除来源 ${s.display_name}？其文档将立即不可检索（软删除，重新添加同名源可恢复）。`)) return
    setBusy(true); setError(''); setNote('')
    try {
      await api(`/api/sources/${s.id}`, { method: 'DELETE' })
      setNote('来源已删除')
      if (editing?.id === s.id) { setEditing(null); setForm(emptyForm) }
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  async function setSecret(s: UserSource) {
    const value = window.prompt(`为 ${s.display_name} 设置 GitHub PAT（只写不回显，留空取消）`)
    if (!value) return
    setError(''); setNote('')
    try {
      await api(`/api/sources/${s.id}/secret`, { method: 'PUT', body: JSON.stringify({ value }) })
      setNote('凭证已更新')
      await load()
    } catch (err) { setError(errorMessage(err)) }
  }

  async function clearSecret(s: UserSource) {
    if (!window.confirm(`移除 ${s.display_name} 的专属凭证？将回退到服务端全局 token。`)) return
    setError(''); setNote('')
    try {
      await api(`/api/sources/${s.id}/secret`, { method: 'DELETE' })
      setNote('凭证已移除')
      await load()
    } catch (err) { setError(errorMessage(err)) }
  }

  async function showRuns(id: string, name: string) {
    setError('')
    try {
      const res = await api<{ runs: SourceSyncRun[] }>(`/api/sources/${id}/runs`)
      setRunsFor({ name, runs: res.runs ?? [] })
    } catch (err) { setError(errorMessage(err)) }
  }

  async function requestAccess(s: DiscoverSource) {
    const message = window.prompt(`向 ${s.owner_user_id ?? '管理员'} 说明申请理由（可留空）`) ?? ''
    setBusy(true); setError(''); setNote('')
    try {
      await api(`/api/sources/${s.id}/access-requests`, { method: 'POST', body: JSON.stringify({ message }) })
      setNote(`已申请访问 ${s.display_name}，等待所有者审批`)
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  async function cancelRequest(id: string) {
    setBusy(true); setError(''); setNote('')
    try {
      await api(`/api/access-requests/${id}`, { method: 'DELETE' })
      setNote('已撤回申请')
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  async function decideRequest(id: string, action: 'approve' | 'deny') {
    setBusy(true); setError(''); setNote('')
    try {
      await api(`/api/access-requests/${id}/${action}`, { method: 'POST', body: '{}' })
      setNote(action === 'approve' ? '已批准，申请人现在可以检索该源' : '已拒绝')
      await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }

  const runBadge = (run?: SourceSyncRun) => {
    if (!run) return <span className="muted small">从未同步</span>
    const tone = run.status === 'success' ? 'green' : run.status === 'error' ? 'red' : 'blue'
    const label = run.status === 'success' ? '成功' : run.status === 'error' ? '失败' : '进行中'
    return <Badge tone={tone}>{label} · {formatDate(run.started_at)}</Badge>
  }

  return (
    <div className="page">
      <header className="page-head">
        <h2>知识源</h2>
        <p className="muted">连接 GitHub 仓库作为知识来源。你创建的源默认只有你自己可检索，可通过读者组或指定用户共享。</p>
      </header>
      {error && <ErrorBox message={error} />}
      {note && <div className="notice subtle">{note}</div>}

      <section className="card">
        <h3>我的源（{data?.managed.length ?? 0}）</h3>
        {(data?.managed.length ?? 0) === 0 && <p className="muted small">还没有管理的源，在下方创建一个。</p>}
        {(data?.managed.length ?? 0) > 0 && <div className="table-card"><table>
          <thead><tr><th>来源</th><th>状态</th><th>文档（活跃/总数）</th><th>已索引</th><th>已摘要</th><th>凭证</th><th>最近运行</th><th /></tr></thead>
          <tbody>
            {data!.managed.map((s) => <tr key={s.id}>
              <td>
                {s.display_name}{' '}
                <Badge tone={s.kind === 'push' ? 'blue' : s.kind === 'confluence' ? 'amber' : 'slate'}>
                  {s.kind === 'push' ? '推送' : s.kind === 'confluence' ? 'Confluence' : 'GitHub'}
                </Badge>
                {s.description && <div className="muted small">{s.description}</div>}
              </td>
              <td><Badge tone={s.status === 'active' ? 'green' : 'amber'}>{s.status}</Badge></td>
              <td>{s.documents_active} / {s.documents_total}</td>
              <td>{s.indexed}</td>
              <td>{s.summarized}</td>
              <td>{s.kind === 'push'
                ? <span className="muted small">—</span>
                : s.has_secret
                  ? <Badge tone="blue">专属</Badge>
                  : <span className="muted small">{s.kind === 'github' ? (data!.token_configured ? '全局' : '无') : '全局/无'}</span>}</td>
              <td>{runBadge(s.last_run)}</td>
              <td>
                {s.kind !== 'push' && s.status !== 'paused' && <button className="button ghost small" disabled={busy} onClick={() => void syncSource(s)}>同步</button>}
                <button className="button ghost small" disabled={busy} onClick={() => void togglePause(s)}>{s.status === 'paused' ? '恢复' : '暂停'}</button>
                <button className="button ghost small" disabled={busy} onClick={() => editSource(s)}>编辑</button>
                <button className="button ghost small" disabled={busy} onClick={() => void showRuns(s.id, s.display_name)}>运行</button>
                {s.kind === 'github' && data!.secrets_enabled && <button className="button ghost small" disabled={busy} onClick={() => void setSecret(s)}>凭证</button>}
                {s.kind === 'github' && data!.secrets_enabled && s.has_secret && <button className="button ghost small" disabled={busy} onClick={() => void clearSecret(s)}>移除凭证</button>}
                <button className="button ghost small danger" disabled={busy} onClick={() => void deleteSource(s)}>删除</button>
              </td>
            </tr>)}
          </tbody>
        </table></div>}

        <h3 style={{ marginTop: 22 }}>{editing ? `编辑 ${editing.display_name}` : '添加知识源'}</h3>
        {!editing && <div className="form-actions" style={{ marginBottom: 12 }}>
          <button className={`button small ${form.kind === 'github' ? 'primary' : 'ghost'}`} onClick={() => setForm({ ...form, kind: 'github' })}>GitHub 仓库</button>
          <button className={`button small ${form.kind === 'confluence' ? 'primary' : 'ghost'}`} onClick={() => setForm({ ...form, kind: 'confluence' })}>Confluence</button>
          <button className={`button small ${form.kind === 'push' ? 'primary' : 'ghost'}`} onClick={() => setForm({ ...form, kind: 'push' })}>推送 API</button>
        </div>}
        <div className="form-grid">
          {form.kind === 'github' && <label className="full">
            GitHub 仓库 URL 或 owner/repo *
            <input value={form.repo_url} disabled={Boolean(editing)} onChange={(e) => setForm({ ...form, repo_url: e.target.value })} placeholder="https://github.com/acme/compute 或 acme/compute" />
          </label>}
          {form.kind === 'github' && <label>
            分支（留空 = 默认分支）
            <input value={form.branch} onChange={(e) => setForm({ ...form, branch: e.target.value })} placeholder="main" />
          </label>}
          {form.kind === 'confluence' && <label>
            Confluence 地址 *
            <input value={form.base_url} disabled={Boolean(editing)} onChange={(e) => setForm({ ...form, base_url: e.target.value })} placeholder="https://wiki.example.com 或 https://team.atlassian.net/wiki" />
          </label>}
          {form.kind === 'confluence' && <label>
            空间 Key *
            <input value={form.space_key} disabled={Boolean(editing)} onChange={(e) => setForm({ ...form, space_key: e.target.value })} placeholder="ENG" />
          </label>}
          {form.kind === 'confluence' && <label>
            账号邮箱（basic auth，可留空）
            <input value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} placeholder="alice@example.com" autoComplete="off" />
          </label>}
          {form.kind === 'confluence' && <label>
            API Token（只写不回显；留空用服务端全局凭证）
            <input type="password" value={form.api_token} onChange={(e) => setForm({ ...form, api_token: e.target.value })} placeholder="ATATT3x…" autoComplete="new-password" />
          </label>}
          {form.kind === 'push' && <label className="full">
            源名称 *（Obsidian 仓库、Notion 导出、CI 推送等共用一个入口）
            <input value={form.name} disabled={Boolean(editing)} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="obsidian-vault" />
          </label>}
          <label>
            读者组 reader_group（留空 = 仅自己与指定用户）
            <select value={form.reader_group} onChange={(e) => setForm({ ...form, reader_group: e.target.value })}>
              <option value="">不共享到组</option>
              {groups.map((g) => <option key={g.id} value={g.name}>{g.name}</option>)}
            </select>
          </label>
          <label className="full">
            描述
            <input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} placeholder="这个源里有什么知识？" />
          </label>
          <label className="full">
            可检索用户（逗号分隔，创建时默认包含自己）
            <input value={form.allowed_users} onChange={(e) => setForm({ ...form, allowed_users: e.target.value })} placeholder="alice, bob" />
          </label>
          {form.kind === 'github' && <label>
            Include 路径前缀（逗号分隔）
            <input value={form.include} onChange={(e) => setForm({ ...form, include: e.target.value })} placeholder="README.md, docs/" />
          </label>}
          {form.kind === 'github' && <label>
            Exclude 路径前缀（逗号分隔）
            <input value={form.exclude} onChange={(e) => setForm({ ...form, exclude: e.target.value })} placeholder="docs/legacy/, drafts/" />
          </label>}
          <label className="full">
            默认标签 default_tags（逗号分隔）
            <input value={form.default_tags} onChange={(e) => setForm({ ...form, default_tags: e.target.value })} placeholder="compute, architecture" />
          </label>
          {!editing && form.kind === 'github' && data?.secrets_enabled && <label className="full">
            GitHub PAT（可选，只写不存储明文；留空用服务端全局 token）
            <input type="password" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} placeholder="ghp_…" autoComplete="new-password" />
          </label>}
        </div>
        {form.kind === 'push' && !editing && <p className="muted small">
          创建后用个人令牌调用 <code>POST /api/sources/&lt;id&gt;/ingest</code> 写入文档（按 external_id 幂等更新，<code>"deleted":true</code> 删除）。
        </p>}
        <div className="form-actions">
          <button className="button primary small" disabled={busy || (form.kind === 'github' ? !form.repo_url.trim() : form.kind === 'confluence' ? !form.base_url.trim() || !form.space_key.trim() : !form.name.trim())} onClick={() => void saveSource()}>
            {editing ? '保存修改' : '创建来源'}
          </button>
          {editing && <button className="button ghost small" disabled={busy} onClick={() => { setEditing(null); setForm(emptyForm) }}>取消编辑</button>}
        </div>
        {!data?.secrets_enabled && <p className="muted small">服务端未配置 KB_SECRET_KEY，无法保存源专属凭证；将使用全局 KB_GITHUB_TOKEN（{data?.token_configured ? '已配置' : '未配置，仅公开仓库'}）。</p>}
      </section>

      {(data?.access_requests.length ?? 0) > 0 && <section className="card">
        <h3>访问申请（{data!.access_requests.length}）</h3>
        <p className="muted small">批准后申请人立即获得该源的检索权限（加入 allowed_users 并回填现有文档 ACL）。</p>
        <div className="table-card"><table>
          <thead><tr><th>申请人</th><th>源</th><th>理由</th><th>时间</th><th /></tr></thead>
          <tbody>
            {data!.access_requests.map((r: AccessRequest) => <tr key={r.id}>
              <td>{r.requester_user_id}</td>
              <td>{r.source_name}</td>
              <td className="muted small">{r.message || '—'}</td>
              <td className="muted small">{formatDate(r.created_at)}</td>
              <td>
                <button className="button secondary small" disabled={busy} onClick={() => void decideRequest(r.id, 'approve')}>批准</button>{' '}
                <button className="button ghost small danger" disabled={busy} onClick={() => void decideRequest(r.id, 'deny')}>拒绝</button>
              </td>
            </tr>)}
          </tbody>
        </table></div>
      </section>}

      {runsFor && <section className="card">
        <h3>运行记录 · {runsFor.name}</h3>
        {runsFor.runs.length === 0 && <p className="muted small">还没有同步运行。</p>}
        {runsFor.runs.length > 0 && <div className="table-card"><table>
          <thead><tr><th>开始</th><th>状态</th><th>新增</th><th>更新</th><th>删除</th><th>未变</th><th>错误</th></tr></thead>
          <tbody>
            {runsFor.runs.map((r) => <tr key={r.id}>
              <td>{formatDate(r.started_at)}</td>
              <td>{runBadge(r)}</td>
              <td>{r.added}</td><td>{r.updated}</td><td>{r.deleted}</td><td>{r.unchanged}</td>
              <td className="muted small">{r.error || '—'}</td>
            </tr>)}
          </tbody>
        </table></div>}
        <div className="form-actions"><button className="button ghost small" onClick={() => setRunsFor(null)}>收起</button></div>
      </section>}

      {(data?.shared.length ?? 0) > 0 && <section className="card">
        <h3>共享给我（{data!.shared.length}）</h3>
        <div className="table-card"><table>
          <thead><tr><th>来源</th><th>描述</th><th>文档</th><th>最近同步</th><th /></tr></thead>
          <tbody>
            {data!.shared.map((s) => <tr key={s.id}>
              <td>{s.display_name}</td>
              <td className="muted small">{s.description || '—'}</td>
              <td>{s.documents_active}</td>
              <td>{formatDate(s.last_synced_at)}</td>
              <td><button className="button ghost small" onClick={() => void showRuns(s.id, s.display_name)}>运行</button></td>
            </tr>)}
          </tbody>
        </table></div>
      </section>}

      {(data?.discover.length ?? 0) > 0 && <section className="card">
        <h3>发现全部（{data!.discover.length}）</h3>
        <p className="muted small">这些源存在但你暂无检索权限，可以直接向所有者申请访问。</p>
        <div className="table-card"><table>
          <thead><tr><th>来源</th><th>描述</th><th>所有者</th><th /></tr></thead>
          <tbody>
            {data!.discover.map((s) => {
              const mine = (data!.my_requests ?? []).find((r) => r.source_id === s.id && r.status === 'pending')
              return <tr key={s.id}>
                <td>{s.display_name}</td>
                <td className="muted small">{s.description || '—'}</td>
                <td>{s.owner_user_id ?? '系统'}</td>
                <td>
                  {mine
                    ? <>
                        <Badge tone="amber">待审批</Badge>{' '}
                        <button className="button ghost small" disabled={busy} onClick={() => void cancelRequest(mine.id)}>撤回</button>
                      </>
                    : <button className="button ghost small" disabled={busy} onClick={() => void requestAccess(s)}>申请访问</button>}
                </td>
              </tr>
            })}
          </tbody>
        </table></div>
      </section>}
    </div>
  )
}

function AdminPage() {
  const [adminParams, setAdminParams] = useSearchParams()
  const tabParam = adminParams.get('tab') ?? 'overview'
  const activeTab = ['overview', 'users', 'groups', 'sources', 'summaries', 'quality'].includes(tabParam) ? tabParam : 'overview'
  const adminTabs = [
    { key: 'overview', label: '概览' },
    { key: 'users', label: '用户' },
    { key: 'groups', label: '组与成员' },
    { key: 'sources', label: 'GitHub 来源' },
    { key: 'summaries', label: '摘要' },
    { key: 'quality', label: '质量' },
  ]
  const [users, setUsers] = useState<AdminUser[]>([])
  const [groups, setGroups] = useState<AdminGroup[]>([])
  const [sources, setSources] = useState<GitHubSourceStatus[]>([])
  const [canSync, setCanSync] = useState(false)
  const [tokenConfigured, setTokenConfigured] = useState(false)
  const [sourceForm, setSourceForm] = useState({
    repo_url: '', branch: '', space_name: '', domain: '', owner_group: '',
    default_group: 'all-employees', reader_group: '', include: '', exclude: '',
    default_tags: '', path_tag_rules: '[]',
  })
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [issued, setIssued] = useState<{ who: string; token: string } | null>(null)
  const [newUser, setNewUser] = useState({ id: '', email: '', display_name: '', groups: '', admin: false })
  const [newGroup, setNewGroup] = useState({ name: '', description: '' })
  const [busy, setBusy] = useState(false)
  const sourceDocuments = sources.reduce((sum, source) => sum + source.documents, 0)
  const [summaryConfigured, setSummaryConfigured] = useState(false)
  const [summaryModel, setSummaryModel] = useState('')
  const [summaryJobs, setSummaryJobs] = useState<SummaryJob[]>([])
  const [summarySourceId, setSummarySourceId] = useState('')
  const [summaryDomain, setSummaryDomain] = useState('')
  const [summaryBusy, setSummaryBusy] = useState(false)

  async function load() {
    try {
      const [u, g, s, sm] = await Promise.all([
        api<{ users: AdminUser[] }>('/api/admin/users'),
        api<{ groups: AdminGroup[] }>('/api/admin/groups'),
        api<{ sources: GitHubSourceStatus[]; can_sync: boolean; token_configured: boolean }>('/api/admin/sources'),
        api<{ configured: boolean; model: string; jobs: SummaryJob[] }>('/api/admin/summaries'),
      ])
      setUsers(u.users ?? []); setGroups(g.groups ?? [])
      setSources(s.sources ?? []); setCanSync(Boolean(s.can_sync))
      setTokenConfigured(Boolean(s.token_configured))
      setSummaryConfigured(Boolean(sm.configured)); setSummaryModel(sm.model ?? '')
      setSummaryJobs(sm.jobs ?? [])
    } catch (err) { setError(errorMessage(err)) }
  }
  useEffect(() => { void load() }, [])
  useEffect(() => {
    if (!summaryJobs.some((job) => job.status === 'running')) return
    const timer = window.setInterval(() => {
      api<{ jobs: SummaryJob[] }>('/api/admin/summaries')
        .then((res) => setSummaryJobs(res.jobs ?? []))
        .catch(() => {})
    }, 2000)
    return () => window.clearInterval(timer)
  }, [summaryJobs])

  async function createUser() {
    setBusy(true); setError(''); setNote('')
    try {
      await api('/api/admin/users', {
        method: 'POST',
        body: JSON.stringify({
          id: newUser.id,
          email: newUser.email,
          display_name: newUser.display_name,
          groups: splitList(newUser.groups),
          is_admin: newUser.admin,
        }),
      })
      setNewUser({ id: '', email: '', display_name: '', groups: '', admin: false })
      setNote('用户已创建'); await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }
  async function createGroup() {
    setBusy(true); setError(''); setNote('')
    try {
      await api('/api/admin/groups', { method: 'POST', body: JSON.stringify(newGroup) })
      setNewGroup({ name: '', description: '' }); setNote('KBGroup 已创建'); await load()
    } catch (err) { setError(errorMessage(err)) } finally { setBusy(false) }
  }
  async function addMember(groupID: string, userID: string) {
    if (!userID) return
    setError(''); setNote('')
    try {
      await api(`/api/admin/groups/${groupID}/members`, {
        method: 'POST', body: JSON.stringify({ user_id: userID }),
      }); setNote('成员已加入'); await load()
    } catch (err) { setError(errorMessage(err)) }
  }
  async function removeMember(groupID: string, userID: string) {
    if (!window.confirm(`把 ${userID} 从该组移除？`)) return
    setError(''); setNote('')
    try {
      await api(`/api/admin/groups/${groupID}/members/${encodeURIComponent(userID)}`, { method: 'DELETE' })
      setNote('成员已移除'); await load()
    } catch (err) { setError(errorMessage(err)) }
  }
  async function issueToken(u: AdminUser) {
    const name = window.prompt(`给 ${u.id} 的令牌名称`, 'pilot-agent')
    if (!name) return
    setError(''); setNote('')
    try {
      const res = await api<{ token: string }>(`/api/admin/users/${encodeURIComponent(u.id)}/tokens`, {
        method: 'POST', body: JSON.stringify({ name, expires_in_days: 30 }),
      })
      setIssued({ who: u.id, token: res.token })
    } catch (err) { setError(errorMessage(err)) }
  }
  async function triggerSync() {
    setBusy(true); setError(''); setNote('正在同步 GitHub 仓库…')
    try {
      const res = await api<{ results: { errors?: string[] }[] }>('/api/admin/sync', { method: 'POST' })
      const errs = (res.results ?? []).flatMap((r) => r.errors ?? [])
      setNote(errs.length > 0
        ? `GitHub 同步完成但有 ${errs.length} 个错误：${errs[0]}`
        : `GitHub 同步完成：${(res.results ?? []).length} 个仓库`)
      await load()
    } catch (err) { setError(errorMessage(err)); setNote('') } finally { setBusy(false) }
  }
  async function reindexAll() {
    if (!window.confirm('重建全部文档的 chunks 与 embedding 可能耗时较长，继续？')) return
    setBusy(true); setError(''); setNote('正在重建全部索引…')
    try {
      const res = await api<{ reindexed: number; failed: number }>('/api/admin/reindex', {
        method: 'POST', body: '{}',
      })
      setNote(`索引重建完成：${res.reindexed} 成功，${res.failed} 失败`)
      await load()
    } catch (err) { setError(errorMessage(err)); setNote('') } finally { setBusy(false) }
  }
  function editSource(s: GitHubSourceStatus) {
    const c = s.config ?? {}
    setSourceForm({
      repo_url: `https://github.com/${s.display_name}`,
      branch: c.branch ?? s.branch ?? '',
      space_name: c.space_name ?? '',
      domain: c.domain ?? s.domain ?? '',
      owner_group: c.owner_group ?? s.owner_group ?? '',
      default_group: c.default_group ?? s.default_group ?? 'all-employees',
      reader_group: c.reader_group ?? s.reader_group ?? '',
      include: (c.include ?? []).join(', '), exclude: (c.exclude ?? []).join(', '),
      default_tags: (c.default_tags ?? []).join(', '),
      path_tag_rules: JSON.stringify(c.path_tag_rules ?? [], null, 2),
    })
    setError(''); setNote('已载入来源配置，修改后点击保存')
  }
  async function saveSource(andSync: boolean) {
    let pathTagRules: unknown
    try {
      pathTagRules = JSON.parse(sourceForm.path_tag_rules.trim() || '[]')
      if (!Array.isArray(pathTagRules)) throw new Error('must be an array')
    } catch {
      setError('path_tag_rules 必须是 JSON 数组'); return
    }
    setBusy(true); setError(''); setNote('正在保存来源配置…')
    try {
      await api('/api/admin/sources/github', {
        method: 'POST',
        body: JSON.stringify({
          repo_url: sourceForm.repo_url.trim(), branch: sourceForm.branch.trim(),
          space_name: sourceForm.space_name.trim(), domain: sourceForm.domain.trim(),
          owner_group: sourceForm.owner_group.trim(), default_group: sourceForm.default_group.trim(),
          reader_group: sourceForm.reader_group.trim(),
          include: splitList(sourceForm.include), exclude: splitList(sourceForm.exclude),
          default_tags: splitList(sourceForm.default_tags), path_tag_rules: pathTagRules,
        }),
      })
      setNote(andSync ? '来源已保存，正在同步…' : '来源已保存')
      await load()
      if (andSync) {
        const res = await api<{ results: { errors?: string[] }[] }>('/api/admin/sync', { method: 'POST' })
        const errs = (res.results ?? []).flatMap((r) => r.errors ?? [])
        setNote(errs.length > 0 ? `同步完成但有错误：${errs[0]}` : '来源已保存并同步完成')
        await load()
      }
    } catch (err) { setError(errorMessage(err)); setNote('') } finally { setBusy(false) }
  }
  async function loadSummaries() {
    const res = await api<{ jobs: SummaryJob[] }>('/api/admin/summaries')
    setSummaryJobs(res.jobs ?? [])
  }
  async function startSummaryJob() {
    setSummaryBusy(true); setError(''); setNote('')
    try {
      const res = await api<{ job: SummaryJob }>('/api/admin/summaries/jobs', {
        method: 'POST',
        body: JSON.stringify({ source_id: summarySourceId, domain: summaryDomain.trim() }),
      })
      setNote(res.job.total > 0 ? `已提交 ${res.job.total} 篇文档的摘要任务` : '没有需要补摘要的文档')
      await loadSummaries()
    } catch (err) { setError(errorMessage(err)) } finally { setSummaryBusy(false) }
  }
  async function cancelSummaryJob(id: string) {
    if (!window.confirm('取消这个摘要任务？已完成的摘要不会回滚。')) return
    setSummaryBusy(true); setError(''); setNote('')
    try {
      await api(`/api/admin/summaries/jobs/${id}/cancel`, { method: 'POST' })
      setNote('摘要任务已取消'); await loadSummaries()
    } catch (err) { setError(errorMessage(err)) } finally { setSummaryBusy(false) }
  }
  async function retrySummaryJob(id: string) {
    setSummaryBusy(true); setError(''); setNote('')
    try {
      await api(`/api/admin/summaries/jobs/${id}/retry-failed`, { method: 'POST' })
      setNote('失败项已重新入队'); await loadSummaries()
    } catch (err) { setError(errorMessage(err)) } finally { setSummaryBusy(false) }
  }
  return (
    <div className="page admin-page">
      <div className="page-heading admin-heading"><div>
        <p className="eyebrow">ADMIN CONSOLE</p><h1>管理台</h1>
        <p className="muted">用户、访问组、GitHub 来源和索引的统一控制面。权限变更在下一次请求立即生效。</p>
      </div></div>
      <nav className="admin-tabs" aria-label="管理台分区">
        {adminTabs.map((tab) => (
          <button
            key={tab.key}
            type="button"
            className={`admin-tab ${activeTab === tab.key ? 'active' : ''}`}
            aria-current={activeTab === tab.key ? 'page' : undefined}
            onClick={() => setAdminParams({ tab: tab.key })}
          >
            {tab.label}
            {tab.key === 'users' && <span className="tab-count">{users.length}</span>}
            {tab.key === 'groups' && <span className="tab-count">{groups.length}</span>}
            {tab.key === 'sources' && <span className="tab-count">{sources.length}</span>}
          </button>
        ))}
      </nav>
      {error && <ErrorBox message={error} />}
      {note && <div className="notice subtle">{note}</div>}
      {issued && <SecretTokenBox label={`${issued.who} 的访问令牌`} token={issued.token} />}

      {activeTab === 'overview' && (
        <div className="admin-overview">
          <div className="stat-grid">
            <button type="button" className="stat-card" onClick={() => setAdminParams({ tab: 'users' })}>
              <span className="stat-label">用户</span>
              <strong>{users.length}</strong>
              <span className="stat-note">管理登录身份与权限</span>
            </button>
            <button type="button" className="stat-card" onClick={() => setAdminParams({ tab: 'groups' })}>
              <span className="stat-label">访问组</span>
              <strong>{groups.length}</strong>
              <span className="stat-note">控制读取范围与归属</span>
            </button>
            <button type="button" className="stat-card" onClick={() => setAdminParams({ tab: 'sources' })}>
              <span className="stat-label">GitHub 来源</span>
              <strong>{sources.length}</strong>
              <span className="stat-note">已连接的文档仓库</span>
            </button>
            <Link className="stat-card" to="/docs">
              <span className="stat-label">来源文档</span>
              <strong>{sourceDocuments}</strong>
              <span className="stat-note">在文档页查看与搜索</span>
            </Link>
          </div>
          <div className="overview-columns">
            <section className="card">
              <h3>来源状态</h3>
              {sources.length === 0 && <p className="muted small">还没有来源。去“GitHub 来源”添加仓库后，同步状态会显示在这里。</p>}
              {sources.map((source) => (
                <div className="overview-source-row" key={source.id}>
                  <div>
                    <strong>{source.display_name}</strong>
                    <span>{source.branch || 'default'} · {source.documents} 篇文档 · {formatDate(source.last_synced_at)}</span>
                  </div>
                  <Badge tone={source.status === 'active' ? 'green' : 'amber'}>{source.status}</Badge>
                </div>
              ))}
              <div className="form-actions">
                <button type="button" className="button primary small" onClick={() => setAdminParams({ tab: 'sources' })}>管理 GitHub 来源</button>
              </div>
            </section>
            <section className="card">
              <h3>管理员入口</h3>
              <div className="overview-links">
                <button type="button" className="overview-link" onClick={() => setAdminParams({ tab: 'users' })}>
                  <strong>用户与令牌</strong><span>创建用户、签发访问令牌</span>
                </button>
                <button type="button" className="overview-link" onClick={() => setAdminParams({ tab: 'groups' })}>
                  <strong>组与成员</strong><span>调整 KBGroup 和成员</span>
                </button>
                <button type="button" className="overview-link" onClick={() => setAdminParams({ tab: 'sources' })}>
                  <strong>来源与索引</strong><span>配置 GitHub 导入并立即同步</span>
                </button>
                <button type="button" className="overview-link" onClick={() => setAdminParams({ tab: 'summaries' })}>
                  <strong>批量摘要</strong><span>为缺失摘要的文档异步生成 summary</span>
                </button>
              </div>
            </section>
          </div>
        </div>
      )}

      {activeTab === 'users' && (<>
      <section className="card">
        <h3>创建用户</h3>
        <div className="form-grid">
          <label>用户 ID<input value={newUser.id} onChange={(e) => setNewUser({ ...newUser, id: e.target.value })} /></label>
          <label>邮箱<input value={newUser.email} onChange={(e) => setNewUser({ ...newUser, email: e.target.value })} /></label>
          <label>显示名<input value={newUser.display_name} onChange={(e) => setNewUser({ ...newUser, display_name: e.target.value })} /></label>
          <label>追加 KBGroup（逗号分隔）<input value={newUser.groups} onChange={(e) => setNewUser({ ...newUser, groups: e.target.value })} placeholder="compute, storage" /></label>
          <label className="checkbox-label"><input type="checkbox" checked={newUser.admin} onChange={(e) => setNewUser({ ...newUser, admin: e.target.checked })} /> 平台管理员（kb-admins）</label>
        </div>
        <div className="form-actions">
          <button className="button primary small" disabled={busy || !newUser.id || !newUser.email} onClick={() => void createUser()}>创建用户</button>
        </div>
      </section>
      <section className="card">
        <h3>用户（{users.length}）</h3>
        <div className="table-card"><table>
          <thead><tr><th>ID</th><th>邮箱</th><th>显示名</th><th>KBGroup</th><th>状态</th><th /></tr></thead>
          <tbody>
            {users.map((u) => <tr key={u.id}>
              <td className="mono">{u.id}</td><td>{u.email}</td><td>{u.display_name || '—'}</td>
              <td>{u.groups.join(', ') || '—'}</td>
              <td>{u.is_admin && <Badge tone="violet">admin</Badge>} {u.active ? 'active' : 'inactive'}</td>
              <td><button className="button ghost small" onClick={() => void issueToken(u)}>签发 Token</button></td>
            </tr>)}
          </tbody>
        </table></div>
      </section>
      </>)}

      {activeTab === 'sources' && (<>
      <section className="card">
        <h3>GitHub 同步与索引</h3>
        <div className="form-actions">
          <button className="button secondary small" disabled={busy || !canSync} onClick={() => void triggerSync()}>
            {busy ? '处理中…' : '立即同步 GitHub'}
          </button>
          <button className="button secondary small" disabled={busy} onClick={() => void reindexAll()}>
            重建全部索引
          </button>
          {!canSync && <span className="muted small">还没有已保存的 GitHub 来源</span>}
        </div>
        <p className="muted small">
          GitHub 访问方式：服务端环境变量 <code>KB_GITHUB_TOKEN</code>{' '}
          {tokenConfigured ? '已配置（可读取私有仓库）' : '未配置（仅适用于公开仓库）'}。Token 不会存进来源配置。
        </p>
        {sources.length === 0 && <p className="muted small">还没有 GitHub 来源，在下方填写仓库地址后保存。</p>}
        {sources.length > 0 && <div className="table-card"><table>
          <thead><tr><th>来源</th><th>状态</th><th>branch / domain</th><th>文档</th><th>最近同步</th><th>commit</th><th /></tr></thead>
          <tbody>
            {sources.map((s) => <tr key={s.id}>
              <td>{s.display_name}</td>
              <td><Badge tone={s.status === 'active' ? 'green' : 'amber'}>{s.status}</Badge></td>
              <td>{s.branch || 'default'} / {s.domain || '—'}</td>
              <td>{s.documents}</td><td>{formatDate(s.last_synced_at)}</td>
              <td className="mono">{s.last_commit ? s.last_commit.slice(0, 8) : '—'}</td>
              <td><button className="button ghost small" onClick={() => editSource(s)}>编辑</button></td>
            </tr>)}
          </tbody>
        </table></div>}
        <h3 style={{ marginTop: 22 }}>添加 / 编辑 GitHub 来源</h3>
        <div className="form-grid">
          <label className="full">
            GitHub 仓库 URL 或 owner/repo *
            <input value={sourceForm.repo_url} onChange={(e) => setSourceForm({ ...sourceForm, repo_url: e.target.value })} placeholder="https://github.com/acme/compute 或 acme/compute" />
          </label>
          <label>
            分支（留空 = 默认分支）
            <input value={sourceForm.branch} onChange={(e) => setSourceForm({ ...sourceForm, branch: e.target.value })} placeholder="main" />
          </label>
          <label>
            Space name（留空 = github:owner/repo）
            <input value={sourceForm.space_name} onChange={(e) => setSourceForm({ ...sourceForm, space_name: e.target.value })} placeholder="compute" />
          </label>
          <label>
            Owner KBGroup *
            <input value={sourceForm.owner_group} onChange={(e) => setSourceForm({ ...sourceForm, owner_group: e.target.value })} placeholder="compute（不存在时自动创建）" />
          </label>
          <label>
            默认可见组 default_group
            <input value={sourceForm.default_group} onChange={(e) => setSourceForm({ ...sourceForm, default_group: e.target.value })} placeholder="all-employees" />
          </label>
          <label>
            源 ACL 组 reader_group（留空=allow_all）
            <input value={sourceForm.reader_group} onChange={(e) => setSourceForm({ ...sourceForm, reader_group: e.target.value })} placeholder="compute-readers" />
          </label>
          <label>
            Domain
            <input value={sourceForm.domain} onChange={(e) => setSourceForm({ ...sourceForm, domain: e.target.value })} placeholder="留空 = repo 名" />
          </label>
          <label>
            Include 路径前缀（逗号分隔）
            <input value={sourceForm.include} onChange={(e) => setSourceForm({ ...sourceForm, include: e.target.value })} placeholder="README.md, docs/" />
          </label>
          <label>
            Exclude 路径前缀（逗号分隔）
            <input value={sourceForm.exclude} onChange={(e) => setSourceForm({ ...sourceForm, exclude: e.target.value })} placeholder="docs/legacy/, drafts/" />
          </label>
          <label className="full">
            Repo 默认标签 default_tags（逗号分隔）
            <input value={sourceForm.default_tags} onChange={(e) => setSourceForm({ ...sourceForm, default_tags: e.target.value })} placeholder="compute, architecture" />
          </label>
          <label className="full">
            path_tag_rules（JSON 数组）
            <textarea className="markdown-input" rows={4} value={sourceForm.path_tag_rules} onChange={(e) => setSourceForm({ ...sourceForm, path_tag_rules: e.target.value })} placeholder='[{"prefix":"docs/adr/","tags":["architecture"],"doc_type":"adr"}]' />
          </label>
        </div>
        <div className="form-actions">
          <button className="button primary small" disabled={busy || !sourceForm.repo_url.trim() || !sourceForm.owner_group.trim()} onClick={() => void saveSource(false)}>保存来源</button>
          <button className="button secondary small" disabled={busy || !sourceForm.repo_url.trim() || !sourceForm.owner_group.trim()} onClick={() => void saveSource(true)}>保存并同步</button>
          <button className="button ghost small" disabled={busy} onClick={() => setSourceForm({ repo_url: '', branch: '', space_name: '', domain: '', owner_group: '', default_group: 'all-employees', reader_group: '', include: '', exclude: '', default_tags: '', path_tag_rules: '[]' })}>清空表单</button>
        </div>
      </section>
      </>)}

      {activeTab === 'groups' && (<>
      <section className="card">
        <h3>创建 KBGroup</h3>
        <div className="form-actions">
          <input value={newGroup.name} onChange={(e) => setNewGroup({ ...newGroup, name: e.target.value })} placeholder="组名，例如 compute" />
          <input value={newGroup.description} onChange={(e) => setNewGroup({ ...newGroup, description: e.target.value })} placeholder="描述（可选）" />
          <button className="button secondary small" disabled={busy || !newGroup.name} onClick={() => void createGroup()}>创建组</button>
        </div>
      </section>

      {groups.map((g) => <section className="card" key={g.id}>
        <h3>{g.name} <span className="muted">· {g.description || '—'}</span></h3>
        <div className="tag-line">
          {g.members.length === 0 && <span className="muted small">暂无用户成员</span>}
          {g.members.map((uid) => <span className="member-chip" key={uid}>
            {users.find((u) => u.id === uid)?.display_name || uid}
            <button className="linkish" onClick={() => void removeMember(g.id, uid)} aria-label={`移除 ${uid}`}>×</button>
          </span>)}
        </div>
        <select className="member-add" value="" onChange={(e) => void addMember(g.id, e.target.value)}>
          <option value="">添加用户…</option>
          {users.filter((u) => !g.members.includes(u.id)).map((u) => (
            <option key={u.id} value={u.id}>{u.id} — {u.email}</option>
          ))}
        </select>
      </section>)}
      </>)}

      {activeTab === 'summaries' && (<>
      <section className="card">
        <h3>批量生成摘要</h3>
        <p className="muted small">
          只选择 summary 去除空白后为空的文档；已有摘要和人工摘要不会被覆盖。生成结果标记为 LLM 来源，人工编辑后会转为人工来源。
        </p>
        {!summaryConfigured && (
          <div className="notice subtle">
            摘要模型尚未配置。启动服务时设置 <code>KB_SUMMARY_LLM_BASE_URL</code> 与 <code>KB_SUMMARY_LLM_MODEL</code> 后重启。
          </div>
        )}
        <div className="form-grid">
          <label>
            来源范围（可选）
            <select value={summarySourceId} onChange={(e) => setSummarySourceId(e.target.value)}>
              <option value="">全部来源</option>
              {sources.map((s) => <option key={s.id} value={s.id}>{s.display_name}</option>)}
            </select>
          </label>
          <label>
            Domain（可选）
            <input value={summaryDomain} onChange={(e) => setSummaryDomain(e.target.value)} placeholder="例如 compute" />
          </label>
        </div>
        <div className="form-actions">
          <button className="button primary small" disabled={summaryBusy || !summaryConfigured} onClick={() => void startSummaryJob()}>
            {summaryBusy ? '处理中…' : '开始批量生成摘要'}
          </button>
          <span className="muted small">模型：{summaryModel || '未配置'} · 异步执行，页面会自动刷新进度</span>
        </div>
      </section>

      <section className="card">
        <h3>最近摘要任务</h3>
        {summaryJobs.length === 0 && <p className="muted small">还没有摘要任务。点击上方按钮为缺失摘要的文档批量生成。</p>}
        {summaryJobs.map((job) => {
          const meta = summaryStatusMeta[job.status] ?? { label: job.status, tone: 'slate' }
          const done = job.succeeded + job.failed + job.skipped
          const pct = job.total > 0 ? Math.round(done / job.total * 100) : 0
          return (
            <div className="summary-job" key={job.id}>
              <div className="summary-job-head">
                <strong className="mono">{job.id.slice(0, 8)}</strong>
                <Badge tone={meta.tone}>{meta.label}</Badge>
                <span className="muted small">{formatDate(job.created_at)} · {job.model || '—'}</span>
                {job.status === 'running' && (
                  <button className="button ghost small" disabled={summaryBusy} onClick={() => void cancelSummaryJob(job.id)}>取消</button>
                )}
                {(job.status === 'partial' || job.status === 'failed') && job.failed > 0 && (
                  <button className="button secondary small" disabled={summaryBusy} onClick={() => void retrySummaryJob(job.id)}>重试失败项</button>
                )}
              </div>
              <div className="progress" aria-label={`任务进度 ${pct}%`}><span style={{ width: `${pct}%` }} /></div>
              <div className="summary-counts">
                <span>总计 <strong>{job.total}</strong></span>
                <span>排队 <strong>{job.queued}</strong></span>
                <span>处理中 <strong>{job.running}</strong></span>
                <span>成功 <strong>{job.succeeded}</strong></span>
                <span>失败 <strong>{job.failed}</strong></span>
                <span>跳过 <strong>{job.skipped}</strong></span>
              </div>
              {job.last_error && <div className="alert error">{job.last_error}</div>}
              {job.errors?.map((e) => (
                <div className="summary-error" key={e.doc_id}>
                  <strong>{e.title}</strong>: {e.error}（{e.attempts} 次）
                </div>
              ))}
            </div>
          )
        })}
      </section>
      </>)}

      {activeTab === 'quality' && <QualityPanel />}
    </div>
  )
}

// QualityPanel is the admin search-quality dashboard (query log aggregates)
// plus the audit-trail CSV export.
function QualityPanel() {
  const [stats, setStats] = useState<QualityStats | null>(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')

  async function load() {
    try {
      setStats(await api<QualityStats>('/api/admin/quality'))
    } catch (err) { setError(errorMessage(err)) }
  }
  useEffect(() => { void load() }, [])

  async function exportAudit() {
    setError(''); setNote('')
    try {
      const headers = new Headers()
      const token = getApiToken()
      const user = getDevUser()
      if (token) headers.set('Authorization', 'Bearer ' + token)
      else if (user) headers.set('X-KB-Dev-User', user)
      const resp = await fetch('/api/admin/audit?format=csv', { headers })
      if (!resp.ok) throw new Error(`导出失败（HTTP ${resp.status}）`)
      const blob = await resp.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `audit-${new Date().toISOString().slice(0, 10)}.csv`
      a.click()
      URL.revokeObjectURL(url)
      setNote('审计日志已导出（最近 30 天）')
    } catch (err) { setError(errorMessage(err)) }
  }

  const pct = (v: number) => `${(v * 100).toFixed(1)}%`
  return (
    <>
      <section className="card">
        <h3>检索质量</h3>
        <p className="muted small">来自查询日志（query_logs）：无结果率是知识覆盖缺口的核心信号。查询日志包含用户 id 与原始查询词，仅 admin 可见。</p>
        {error && <ErrorBox message={error} />}
        {!stats && !error && <Loading />}
        {stats && <div className="table-card"><table>
          <thead><tr><th>窗口</th><th>查询数</th><th>无结果</th><th>无结果率</th></tr></thead>
          <tbody>
            {stats.windows.map((w) => <tr key={w.days}>
              <td>最近 {w.days} 天</td>
              <td>{w.queries}</td>
              <td>{w.no_results}</td>
              <td>{w.no_results > 0 ? <Badge tone={w.no_result_rate > 0.2 ? 'red' : 'amber'}>{pct(w.no_result_rate)}</Badge> : <Badge tone="green">0%</Badge>}</td>
            </tr>)}
          </tbody>
        </table></div>}
      </section>

      {stats && (stats.top_queries.length > 0 || stats.no_result_samples.length > 0) && <section className="card">
        <h3>高频查询（30 天）</h3>
        {stats.top_queries.length === 0 && <p className="muted small">还没有查询记录。</p>}
        {stats.top_queries.length > 0 && <div className="table-card"><table>
          <thead><tr><th>查询词</th><th>次数</th><th>结果</th></tr></thead>
          <tbody>
            {stats.top_queries.map((q) => <tr key={q.query}>
              <td><code>{q.query}</code></td>
              <td>{q.count}</td>
              <td>{q.no_result ? <Badge tone="red">始终无结果</Badge> : <span className="muted small">有结果</span>}</td>
            </tr>)}
          </tbody>
        </table></div>}

        {stats.no_result_samples.length > 0 && <>
          <h3 style={{ marginTop: 18 }}>最近无结果查询</h3>
          <div className="table-card"><table>
            <thead><tr><th>查询词</th><th>用户</th><th>时间</th></tr></thead>
            <tbody>
              {stats.no_result_samples.map((s, i) => <tr key={i}>
                <td><code>{s.query}</code></td>
                <td className="muted small">{s.principal_id}</td>
                <td className="muted small">{formatDate(s.ts)}</td>
              </tr>)}
            </tbody>
          </table></div>
        </>}
      </section>}

      <section className="card">
        <h3>审计导出</h3>
        <p className="muted small">导出最近 30 天的审计事件（owner 转移、生命周期、复核、访问授权等）为 CSV。</p>
        {note && <div className="notice subtle">{note}</div>}
        <div className="form-actions">
          <button className="button secondary small" onClick={() => void exportAudit()}>导出审计 CSV</button>
        </div>
      </section>
    </>
  )
}

function NotFound() {
  return (
    <div className="page">
      <div className="empty-card">
        <h1>页面不存在</h1>
        <p>这个地址没有对应的页面。</p>
        <Link to="/" className="button primary">回到搜索</Link>
      </div>
    </div>
  )
}

function splitList(value: string): string[] {
  return value
    .split(/[,，\n]/)
    .map((v) => v.trim())
    .filter(Boolean)
}
