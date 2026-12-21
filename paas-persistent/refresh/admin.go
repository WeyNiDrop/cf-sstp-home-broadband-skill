package main

// Admin frontend: status, manual refresh, refresh-interval setting.
// Served on 127.0.0.1:19091 and exposed by the edge under /admin*.
// Enabled only when ADMIN_PASSWORD (>= 12 chars) is set.
//
// Brute-force protection:
//   - per-IP: 5 failed logins lock that IP for 15m, doubling on repeat
//     (cap 2h);
//   - global: 20 failed logins within 10m lock all logins for 15m
//     (covers spoofed X-Forwarded-For rotation);
//   - failed logins are delayed 1s; password compared in constant time;
//   - sessions are random 256-bit tokens, HttpOnly/Secure/SameSite=Strict
//     cookies, 12h expiry; POST APIs also require a custom header.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	adminPassword = os.Getenv("ADMIN_PASSWORD")

	adminMu         sync.Mutex
	sessions        = map[string]time.Time{}
	loginFails      = map[string]*failInfo{}
	globalFails     []time.Time
	globalLockUntil time.Time

	statusMu         sync.Mutex
	refreshing       bool
	lastRefreshStart time.Time
	lastRefreshEnd   time.Time
	nextRefresh      time.Time
	lastTrigger      string

	triggerCh         = make(chan string, 1)
	intervalChangedCh = make(chan struct{}, 1)
	intervalMu        sync.Mutex
)

type failInfo struct {
	count     int
	lockLevel int
	lockUntil time.Time
}

func currentInterval() int {
	intervalMu.Lock()
	defer intervalMu.Unlock()
	return interval
}

func setInterval(sec int) {
	intervalMu.Lock()
	interval = sec
	intervalMu.Unlock()
	saveState()
	select {
	case intervalChangedCh <- struct{}{}:
	default:
	}
}

func stateFile() string {
	if v := os.Getenv("ADMIN_STATE_FILE"); v != "" {
		return v
	}
	if _, err := os.Stat("/data"); err == nil {
		probe := "/data/.admin-write-probe"
		if os.WriteFile(probe, []byte("ok"), 0600) == nil {
			os.Remove(probe)
			return "/data/admin-state.json"
		}
	}
	return filepath.Join(dir, "admin-state.json")
}

func loadState() {
	b, err := os.ReadFile(stateFile())
	if err != nil {
		return
	}
	var s struct {
		IntervalSeconds int `json:"interval_seconds"`
	}
	if json.Unmarshal(b, &s) == nil && s.IntervalSeconds >= 300 && s.IntervalSeconds <= 86400 {
		intervalMu.Lock()
		interval = s.IntervalSeconds
		intervalMu.Unlock()
		log.Printf("admin: refresh interval restored to %ds", s.IntervalSeconds)
	}
}

func saveState() {
	b, _ := json.Marshal(map[string]int{"interval_seconds": currentInterval()})
	if err := writeAtomic(stateFile(), string(b)); err != nil {
		log.Printf("admin: save state failed: %v", err)
	}
}

// runRefresh executes one refresh cycle if none is running.
func runRefresh(trigger string) bool {
	statusMu.Lock()
	if refreshing {
		statusMu.Unlock()
		return false
	}
	refreshing = true
	lastRefreshStart = time.Now()
	lastTrigger = trigger
	statusMu.Unlock()

	refreshOnce()

	statusMu.Lock()
	refreshing = false
	lastRefreshEnd = time.Now()
	statusMu.Unlock()
	return true
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func loginLockRemaining(ip string) time.Duration {
	adminMu.Lock()
	defer adminMu.Unlock()
	now := time.Now()
	if now.Before(globalLockUntil) {
		return globalLockUntil.Sub(now)
	}
	if f := loginFails[ip]; f != nil && now.Before(f.lockUntil) {
		return f.lockUntil.Sub(now)
	}
	return 0
}

func recordLoginFail(ip string) {
	adminMu.Lock()
	defer adminMu.Unlock()
	now := time.Now()
	f := loginFails[ip]
	if f == nil {
		f = &failInfo{}
		loginFails[ip] = f
	}
	f.count++
	if f.count >= 5 {
		f.lockLevel++
		d := 15 * time.Minute
		for i := 1; i < f.lockLevel && d < 2*time.Hour; i++ {
			d *= 2
		}
		f.lockUntil = now.Add(d)
		f.count = 0
		log.Printf("admin: login locked for %s (%s)", ip, d)
	}
	cutoff := now.Add(-10 * time.Minute)
	kept := globalFails[:0]
	for _, t := range globalFails {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	globalFails = append(kept, now)
	if len(globalFails) >= 20 {
		globalLockUntil = now.Add(15 * time.Minute)
		globalFails = nil
		log.Printf("admin: global login lock engaged (15m)")
	}
}

func recordLoginSuccess(ip string) {
	adminMu.Lock()
	defer adminMu.Unlock()
	delete(loginFails, ip)
}

func newSession() string {
	b := make([]byte, 32)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	adminMu.Lock()
	sessions[tok] = time.Now().Add(12 * time.Hour)
	adminMu.Unlock()
	return tok
}

func validSession(r *http.Request) bool {
	c, err := r.Cookie("admin_session")
	if err != nil || c.Value == "" {
		return false
	}
	adminMu.Lock()
	defer adminMu.Unlock()
	exp, ok := sessions[c.Value]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(sessions, c.Value)
		return false
	}
	return true
}

func securityHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w)
		if !validSession(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("X-Admin-Request") != "1" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		next(w, r)
	}
}

func adminLogin(w http.ResponseWriter, r *http.Request) {
	securityHeaders(w)
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ip := clientIP(r)
	if remain := loginLockRemaining(ip); remain > 0 {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many failed attempts, try again later", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	got := sha256.Sum256([]byte(body.Password))
	want := sha256.Sum256([]byte(adminPassword))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		recordLoginFail(ip)
		time.Sleep(time.Second)
		log.Printf("admin: failed login from %s", ip)
		http.Error(w, "wrong password", http.StatusUnauthorized)
		return
	}
	recordLoginSuccess(ip)
	http.SetCookie(w, &http.Cookie{
		Name:     "admin_session",
		Value:    newSession(),
		Path:     "/admin",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   12 * 3600,
	})
	log.Printf("admin: login ok from %s", ip)
	w.WriteHeader(http.StatusNoContent)
}

func adminLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("admin_session"); err == nil {
		adminMu.Lock()
		delete(sessions, c.Value)
		adminMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "admin_session", Value: "", Path: "/admin", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func adminStatus(w http.ResponseWriter, r *http.Request) {
	type poolItem struct {
		Name  string `json:"name"`
		Alive bool   `json:"alive"`
		Delay int    `json:"delay_ms"`
	}
	pool := []poolItem{}
	for _, cc := range country {
		for _, s := range providerState(cc) {
			pool = append(pool, poolItem{Name: s.Name, Alive: s.Alive, Delay: s.Delay})
		}
	}
	statusMu.Lock()
	resp := map[string]interface{}{
		"refreshing":       refreshing,
		"last_trigger":     lastTrigger,
		"last_start":       fmtTime(lastRefreshStart),
		"last_end":         fmtTime(lastRefreshEnd),
		"next_refresh":     fmtTime(nextRefresh),
		"interval_seconds": currentInterval(),
		"pool":             pool,
		"server_time":      time.Now().Format(time.RFC3339),
	}
	statusMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func adminRefresh(w http.ResponseWriter, r *http.Request) {
	statusMu.Lock()
	busy := refreshing
	statusMu.Unlock()
	if busy {
		http.Error(w, "refresh already running", http.StatusConflict)
		return
	}
	select {
	case triggerCh <- "manual":
		w.WriteHeader(http.StatusAccepted)
	default:
		http.Error(w, "refresh already queued", http.StatusConflict)
	}
}

func adminInterval(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes int `json:"minutes"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.Minutes < 5 || body.Minutes > 1440 {
		http.Error(w, "minutes must be 5-1440", http.StatusBadRequest)
		return
	}
	setInterval(body.Minutes * 60)
	log.Printf("admin: refresh interval set to %dm", body.Minutes)
	w.WriteHeader(http.StatusNoContent)
}

func adminPage(w http.ResponseWriter, r *http.Request) {
	securityHeaders(w)
	if r.URL.Path == "/admin" {
		http.Redirect(w, r, "/admin/", http.StatusFound)
		return
	}
	if r.URL.Path != "/admin/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if validSession(r) {
		w.Write([]byte(dashboardHTML))
	} else {
		w.Write([]byte(loginHTML))
	}
}

func startAdmin() {
	if adminPassword == "" {
		log.Printf("admin: ADMIN_PASSWORD not set, admin frontend disabled")
		return
	}
	if len(adminPassword) < 12 {
		log.Printf("admin: ADMIN_PASSWORD too short (<12), admin frontend disabled")
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/admin", adminPage)
	mux.HandleFunc("/admin/", adminPage)
	mux.HandleFunc("/admin/login", adminLogin)
	mux.HandleFunc("/admin/logout", requireAuth(adminLogout))
	mux.HandleFunc("/admin/api/status", requireAuth(adminStatus))
	mux.HandleFunc("/admin/api/refresh", requireAuth(adminRefresh))
	mux.HandleFunc("/admin/api/interval", requireAuth(adminInterval))
	srv := &http.Server{
		Addr:              "127.0.0.1:19091",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("admin: listening on 127.0.0.1:19091")
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("admin: server error: %v", err)
		}
	}()
}

const loginHTML = `<!doctype html><html lang="zh"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Harbor 管理</title>
<style>body{font-family:system-ui,sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;background:#0f172a;color:#e2e8f0}
.card{background:#1e293b;padding:2rem;border-radius:12px;width:min(90vw,340px)}h1{font-size:1.2rem;margin:0 0 1rem}
input,button{width:100%;padding:.7rem;border-radius:8px;border:1px solid #334155;box-sizing:border-box;font-size:1rem}
input{background:#0f172a;color:#e2e8f0;margin-bottom:.8rem}button{background:#2563eb;color:#fff;border:0;cursor:pointer}
.err{color:#f87171;min-height:1.2em;font-size:.9rem}</style></head><body>
<div class="card"><h1>Harbor 管理登录</h1>
<input id="pw" type="password" placeholder="管理密码" autocomplete="current-password">
<div class="err" id="err"></div><button id="btn">登录</button></div>
<script>
async function login(){
  const r=await fetch('/admin/login',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({password:document.getElementById('pw').value})});
  if(r.ok){location.reload();}
  else{document.getElementById('err').textContent=r.status===429?'失败次数过多，已暂时锁定，请稍后再试':'密码错误';}
}
document.getElementById('btn').onclick=login;
document.getElementById('pw').onkeydown=e=>{if(e.key==='Enter')login();};
</script></body></html>`

const dashboardHTML = `<!doctype html><html lang="zh"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Harbor 管理</title>
<style>body{font-family:system-ui,sans-serif;margin:0;background:#0f172a;color:#e2e8f0;padding:1.2rem}
.wrap{max-width:720px;margin:0 auto}h1{font-size:1.3rem}.card{background:#1e293b;border-radius:12px;padding:1rem 1.2rem;margin-bottom:1rem}
table{width:100%;border-collapse:collapse}td,th{padding:.45rem .3rem;text-align:left;border-bottom:1px solid #334155}
.ok{color:#4ade80}.bad{color:#f87171}button{background:#2563eb;color:#fff;border:0;padding:.6rem 1.1rem;border-radius:8px;cursor:pointer;font-size:.95rem}
button:disabled{background:#475569;cursor:default}input{padding:.55rem;border-radius:8px;border:1px solid #334155;background:#0f172a;color:#e2e8f0;width:6rem}
.row{display:flex;gap:.7rem;align-items:center;flex-wrap:wrap}.muted{color:#94a3b8;font-size:.9rem}</style></head><body>
<div class="wrap"><h1>Harbor 管理</h1>
<div class="card"><div class="row"><button id="refresh">立即刷新出口</button>
<span class="muted" id="state">加载中…</span></div>
<p class="muted" id="times"></p></div>
<div class="card"><h3>当前出口池</h3><table><thead><tr><th>节点</th><th>状态</th><th>延迟</th></tr></thead>
<tbody id="pool"></tbody></table></div>
<div class="card"><h3>自动刷新频率</h3><div class="row">
<input id="minutes" type="number" min="5" max="1440"><span>分钟</span>
<button id="save">保存</button><span class="muted" id="saved"></span></div></div>
<div class="row"><button id="logout">退出登录</button></div></div>
<script>
const H={'X-Admin-Request':'1','Content-Type':'application/json'};
function fmt(t){return t?new Date(t).toLocaleString():'—';}
async function load(){
  const r=await fetch('/admin/api/status');
  if(r.status===401){location.reload();return;}
  const s=await r.json();
  document.getElementById('state').textContent=s.refreshing?'正在刷新…':'空闲';
  document.getElementById('refresh').disabled=s.refreshing;
  document.getElementById('times').textContent=
    '上次刷新: '+fmt(s.last_end)+' ('+(s.last_trigger||'—')+') · 下次计划: '+fmt(s.next_refresh);
  const m=document.getElementById('minutes');
  if(document.activeElement!==m)m.value=Math.round(s.interval_seconds/60);
  document.getElementById('pool').innerHTML=s.pool.length?s.pool.map(p=>
    '<tr><td>'+p.name+'</td><td class="'+(p.alive?'ok':'bad')+'">'+(p.alive?'存活':'失效')+
    '</td><td>'+(p.delay_ms?p.delay_ms+' ms':'—')+'</td></tr>').join('')
    :'<tr><td colspan="3" class="muted">暂无数据</td></tr>';
}
document.getElementById('refresh').onclick=async()=>{
  await fetch('/admin/api/refresh',{method:'POST',headers:H});load();};
document.getElementById('save').onclick=async()=>{
  const v=parseInt(document.getElementById('minutes').value,10);
  const r=await fetch('/admin/api/interval',{method:'POST',headers:H,body:JSON.stringify({minutes:v})});
  document.getElementById('saved').textContent=r.ok?'已保存':'保存失败（5–1440 分钟）';load();};
document.getElementById('logout').onclick=async()=>{
  await fetch('/admin/logout',{method:'POST',headers:H});location.reload();};
load();setInterval(load,5000);
</script></body></html>`
