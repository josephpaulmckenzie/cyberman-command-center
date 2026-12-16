package main

// Command Center web UI (v1.3 polish): Cyberman header with status
// pills, charcoal-navy/silver/teal gradient cards, readable status
// summaries (raw JSON behind a details toggle), prominent camera
// cards, and a real music player (art, progress, round SVG
// replay/play-pause/skip, volume slider, synced lyrics via LRCLIB).

const uiHTML = `<!doctype html><html><head><meta charset="utf-8">
<title>Cyberman Command Center</title><meta name="viewport" content="width=device-width,initial-scale=1">
<style>
:root{--bg:#070b10;--card:#121a24;--card2:#0d141d;--edge:#26364a;--teal:#2ce8d5;--teal-dim:#159e8f;--silver:#d7e1ec;--muted:#8496a8;--red:#ff6b5e;--amber:#ffb35c}
*{box-sizing:border-box}
body{margin:0;color:var(--silver);font:15px -apple-system,Helvetica,Arial,sans-serif;padding:26px;
 background:radial-gradient(900px 500px at 15% -5%,rgba(44,232,213,.14),transparent 60%),radial-gradient(800px 500px at 95% 0%,rgba(64,120,255,.12),transparent 60%),linear-gradient(180deg,#0a1119,var(--bg))}
header{display:flex;flex-wrap:wrap;align-items:center;gap:16px;margin-bottom:20px}
.logo{width:54px;height:54px;border-radius:50%;flex:0 0 auto;background:radial-gradient(circle at 35% 30%,#e8f2f8,#9fb4c6 45%,#54687c 75%,#2b3a4a);box-shadow:0 0 22px rgba(44,232,213,.45),inset 0 0 0 3px rgba(44,232,213,.35);position:relative}
.logo:after{content:"";position:absolute;left:50%;top:50%;width:16px;height:16px;border-radius:50%;transform:translate(-50%,-50%);background:radial-gradient(circle,#bffff5,var(--teal) 60%,#0a6e63);box-shadow:0 0 14px var(--teal)}
h1{margin:0;font-size:30px;letter-spacing:.5px;background:linear-gradient(90deg,#f2f7fb,#a9c3d8 55%,var(--teal));-webkit-background-clip:text;background-clip:text;color:transparent}
.sub{color:var(--muted);margin:3px 0 0}
.pills{display:flex;flex-wrap:wrap;gap:8px;margin-left:auto}
.pill{display:inline-flex;align-items:center;gap:7px;border:1px solid var(--edge);background:rgba(18,26,36,.8);border-radius:999px;padding:6px 13px;font-size:13px;color:var(--muted)}
.pill .dot{width:9px;height:9px;border-radius:50%;background:#4a5a6c}
.pill.on{color:var(--silver);border-color:rgba(44,232,213,.55)}
.pill.on .dot{background:var(--teal);box-shadow:0 0 9px var(--teal)}
.pill.armed{color:#ffd9d4;border-color:rgba(255,107,94,.7)}
.pill.armed .dot{background:var(--red);box-shadow:0 0 10px var(--red);animation:pulse 1.4s infinite}
@keyframes pulse{50%{opacity:.35}}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(330px,1fr));gap:16px}
.card{background:linear-gradient(165deg,var(--card),var(--card2));border:1px solid var(--edge);border-radius:18px;padding:18px;box-shadow:0 10px 28px rgba(0,0,0,.38)}
.card.cam{border-color:rgba(44,232,213,.4)}
.card h2{margin:0 0 12px;font-size:13px;letter-spacing:2.5px;color:var(--teal);display:flex;align-items:center;gap:8px}
.card h2:after{content:"";flex:1;height:1px;background:linear-gradient(90deg,rgba(44,232,213,.45),transparent)}
button{background:linear-gradient(180deg,rgba(44,232,213,.14),rgba(44,232,213,.05));color:var(--teal);border:1px solid rgba(44,232,213,.6);border-radius:11px;padding:8px 14px;margin:3px;cursor:pointer;font-size:14px;transition:all .15s}
button:hover{background:rgba(44,232,213,.22);box-shadow:0 0 12px rgba(44,232,213,.3)}
button.danger{color:#ffb3aa;border-color:rgba(255,107,94,.65);background:linear-gradient(180deg,rgba(255,107,94,.16),rgba(255,107,94,.05))}
input{background:#0a1017;color:var(--silver);border:1px solid var(--edge);border-radius:11px;padding:10px 12px;width:100%;margin:4px 0;font-size:14px}
input:focus{outline:none;border-color:var(--teal);box-shadow:0 0 0 3px rgba(44,232,213,.18)}
.muted{color:var(--muted)}.ok{color:var(--teal)}.bad{color:#ff9d7a}.armedtxt{color:var(--red);font-weight:600}
pre{white-space:pre-wrap;word-break:break-word;font:12px ui-monospace,Menlo,monospace;color:var(--muted)}
details{margin-top:8px}summary{cursor:pointer;color:var(--muted);font-size:12.5px}
.clip{border-top:1px solid var(--edge);padding:8px 0;font-size:14px}
.kv{display:grid;grid-template-columns:auto 1fr;gap:3px 14px;font-size:14px;margin:6px 0}
.kv b{color:var(--muted);font-weight:500}
img.frame{max-width:100%;border-radius:13px;margin-top:10px;border:1px solid var(--edge)}
a.save{color:var(--teal);border:1px solid rgba(44,232,213,.6);border-radius:11px;padding:8px 14px;text-decoration:none;display:inline-block;margin-top:8px;background:rgba(44,232,213,.08)}
/* music player */
.player{display:flex;gap:16px;align-items:center}
.art{width:112px;height:112px;border-radius:14px;flex:0 0 auto;border:1px solid var(--edge);background:radial-gradient(circle at 50% 42%,rgba(44,232,213,.28),transparent 55%),linear-gradient(160deg,#1a2838,#0c141f);display:flex;align-items:center;justify-content:center;overflow:hidden}
.art img{width:100%;height:100%;object-fit:cover}
.track{min-width:0;flex:1}
.track .title{font-size:18px;font-weight:650;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.track .artist{color:var(--teal);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.track .album{color:var(--muted);font-size:13px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.progress{height:7px;border-radius:99px;background:#1c2a3a;margin:14px 0 5px;overflow:hidden}
.progress>div{height:100%;width:0;border-radius:99px;background:linear-gradient(90deg,var(--teal-dim),var(--teal));box-shadow:0 0 10px rgba(44,232,213,.7);transition:width .6s linear}
.times{display:flex;justify-content:space-between;color:var(--muted);font-size:12.5px}
.transport{display:flex;align-items:center;justify-content:center;gap:20px;margin:12px 0 4px}
.round{width:58px;height:58px;border-radius:50%;padding:0;display:flex;align-items:center;justify-content:center}
.round.big{width:76px;height:76px;background:radial-gradient(circle at 35% 30%,rgba(44,232,213,.4),rgba(44,232,213,.12));box-shadow:0 0 20px rgba(44,232,213,.35)}
.round svg{width:26px;height:26px;fill:var(--teal)}
.round.big svg{width:34px;height:34px}
.volrow{display:flex;align-items:center;gap:10px;margin-top:10px}
.volrow input[type=range]{flex:1;accent-color:var(--teal);padding:0}
.lyrics{margin-top:14px;border-top:1px solid var(--edge);padding-top:10px}
.lyrics h3{margin:0 0 8px;font-size:12px;letter-spacing:2px;color:var(--muted)}
.lyricbox{max-height:190px;overflow-y:auto;padding-right:6px;font-size:14.5px;line-height:1.55}
.lyricbox .line{color:var(--muted);padding:1px 6px;border-radius:6px}
.lyricbox .line.cur{color:#eafffb;background:rgba(44,232,213,.16);font-weight:650}
.lyricbox pre{font:14px -apple-system,Helvetica,Arial,sans-serif;color:var(--silver)}
</style></head><body>
<header>
 <div class="logo"></div>
 <div><h1>Cyberman Command Center</h1><div class="sub">Phone · Watch · Lights · Cameras · Mac — one place</div></div>
 <div class="pills">
  <span class="pill" id="pillPhone"><span class="dot"></span>Phone</span>
  <span class="pill" id="pillLights"><span class="dot"></span>Lights</span>
  <span class="pill" id="pillMac"><span class="dot"></span>Mac</span>
  <span class="pill" id="pillCamera"><span class="dot"></span>Camera</span>
 </div>
</header>
<div class="grid">
 <div class="card"><h2>PHONE</h2><div id="phone" class="muted">Checking…</div>
  <button onclick="act('/api/ring')">Ring</button><button onclick="phonePhoto(false)">Rear photo</button><button onclick="phonePhoto(true)">Front photo</button>
  <button onclick="act('/api/battery')">Battery</button><div id="photoOut"></div></div>
 <div class="card cam"><h2>PHONE SECURITY CAMERA</h2><div id="phonecam" class="muted">Checking…</div>
  <button class="danger" onclick="phoneCamArm(false)">Arm rear</button><button class="danger" onclick="phoneCamArm(true)">Arm front</button><button onclick="phoneCamDisarm()">Disarm</button><br>
  <button onclick="phoneLive(true)">Live view</button><button onclick="phoneLive(false)">Stop live</button>
  <div id="phonecamOut"></div>
  <div class="muted">Armed = motion buzzes your watch with a snapshot (max 1/min), saved to CybermanServer. Keep the phone plugged in; Android shows the camera dot. Live view is home-Wi-Fi only.</div></div>
 <div class="card cam"><h2>MAC CAMERA</h2><div id="maccam" class="muted">Checking…</div>
  <button class="danger" onclick="macCamArm(true)">Arm Mac camera</button><button onclick="macCamArm(false)">Disarm</button><br>
  <button onclick="macPreview(true)">Preview</button><button onclick="macPreview(false)">Stop preview</button>
  <button onclick="macSnapshot()">Save snapshot (.jpg)</button>
  <div id="maccamOut"></div>
  <div class="muted">Mac webcam motion buzzes your watch with a snapshot; snapshots save in ~/.cyberman-command-center/snapshots and CybermanServer. Green camera light stays on while armed/previewing. Needs ffmpeg: <b>sudo port install ffmpeg</b> (MacPorts). First use may ask Camera permission — System Settings → Privacy &amp; Security → Camera.</div></div>
 <div class="card"><h2>MUSIC</h2>
  <div class="player">
   <div class="art" id="npArt"><svg width="52" height="52" viewBox="0 0 24 24" fill="none" stroke="#2ce8d5" stroke-width="1.4"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.6" fill="#2ce8d5" stroke="none"/><path d="M12 3a9 9 0 0 1 7.8 4.5M12 21a9 9 0 0 1-7.8-4.5" stroke-linecap="round"/></svg></div>
   <div class="track">
    <div class="title" id="npTitle">Nothing playing</div>
    <div class="artist" id="npArtist">—</div>
    <div class="album" id="npAlbum"></div>
   </div>
  </div>
  <div class="progress"><div id="npBar"></div></div>
  <div class="times"><span id="npPos">0:00</span><span id="npDur"></span></div>
  <div class="transport">
   <button class="round" title="Replay" aria-label="Replay" onclick="music('replay')"><svg viewBox="0 0 24 24"><path d="M12 5V1.8L6.8 6 12 10.2V7c3.3 0 6 2.7 6 6s-2.7 6-6 6-6-2.7-6-6H4c0 4.4 3.6 8 8 8s8-3.6 8-8-3.6-8-8-8z"/></svg></button>
   <button class="round big" id="npPlayBtn" title="Play/Pause" aria-label="Play or pause" onclick="music('playpause')"><svg viewBox="0 0 24 24" id="npPlayIcon"><path d="M8 5v14l11-7z"/></svg></button>
   <button class="round" title="Skip / next" aria-label="Skip to next" onclick="music('next')"><svg viewBox="0 0 24 24"><path d="M6 6l8.5 6L6 18zM16 6h2.5v12H16z"/></svg></button>
  </div>
  <div class="volrow">
   <button onclick="music('volumeDown')" title="Volume down">Vol −</button>
   <input type="range" id="npVol" min="0" max="100" value="50" onchange="setVolume(this.value)" title="Volume">
   <button onclick="music('volumeUp')" title="Volume up">Vol +</button>
  </div>
  <input id="artist" placeholder="Play artist… e.g. Bob Dylan">
  <button onclick="playArtist()">Play artist</button>
  <div class="lyrics"><h3>LYRICS</h3><div class="lyricbox" id="lyricBox"><span class="muted">Lyrics appear here when a song plays (via LRCLIB; only title/artist/album/duration are sent).</span></div></div>
 </div>
 <div class="card"><h2>LIGHTS</h2><div id="lights" class="muted">Checking…</div>
  <button onclick="lights('on')">On</button><button onclick="lights('off')">Off</button>
  <button onclick="lights('movie')">Movie</button><button onclick="lights('night')">Night</button>
  <button onclick="lights('focus')">Focus</button><button onclick="lights('sunrise')">Sunrise</button>
  <button onclick="lights('party')">Party</button></div>
 <div class="card"><h2>TEXTS</h2><div id="texts" class="muted">Read latest texts from the phone.</div>
  <button onclick="readTexts()">Read texts</button>
  <input id="textTo" placeholder="Name or number"><input id="textMsg" placeholder="Message">
  <button onclick="sendText()">Send text…</button></div>
 <div class="card"><h2>CLIPBOARD</h2><div id="macclip" class="muted">Mac clipboard not fetched yet.</div>
  <button onclick="fetchMacClip()">Fetch Mac clipboard</button>
  <input id="clipText" placeholder="Text to put on Mac / send to phone">
  <button onclick="setMacClip()">Set Mac clipboard</button>
  <button onclick="sendPhoneClip()">Send to phone</button>
  <button onclick="fetchPhoneClips()">Fetch phone clips</button>
  <div id="clips"></div></div>
 <div class="card"><h2>SPARK</h2><div class="muted">Ask Spark (via phone relay; reply can take a minute)</div>
  <input id="sparkMsg" placeholder="Message for Spark…">
  <button onclick="askSpark()">Ask Spark</button><pre id="sparkOut"></pre></div>
 <div class="card"><h2>MAC AGENT</h2><div id="mac" class="muted">Checking…</div></div>
 <div class="card"><h2>SETTINGS</h2>
  <input id="phoneHost" placeholder="Phone IP (Moto G on home Wi-Fi)">
  <input id="phoneToken" type="password" placeholder="Phone API token (from CybermanWatch Command Center card)">
  <input id="macToken" type="password" placeholder="CybermanMac agent token">
  <input id="serverHost" placeholder="CybermanServer IP (iPhone, for snapshot saves)">
  <input id="macCameraDevice" placeholder="Mac camera device index (0 = FaceTime usually)">
  <button onclick="saveSettings()">Save settings</button>
  <div id="setMsg" class="muted"></div></div>
</div>
<pre id="log"></pre>
<script>
const $=id=>document.getElementById(id);
const esc=s=>String(s==null?'':s).replace(/&/g,'&amp;').replace(/</g,'&lt;');
function log(m){$('log').textContent=(typeof m==='string'?m:JSON.stringify(m,null,1))+'\n'+$('log').textContent}
async function j(u,o){const r=await fetch(u,o);return r.json()}
function pill(id,state,label){const el=$(id);el.className='pill'+(state==='on'?' on':state==='armed'?' armed':'');el.innerHTML='<span class="dot"></span>'+esc(label)}
function details(data){return '<details><summary>Details</summary><pre>'+esc(JSON.stringify(data,null,1))+'</pre></details>'}
function kv(rows){return '<div class="kv">'+rows.filter(r=>r[1]!==''&&r[1]!=null).map(r=>'<b>'+esc(r[0])+'</b><span>'+r[1]+'</span>').join('')+'</div>'}
let lastStatus=null;
async function refresh(){
 const s=await j('/api/ui/status');lastStatus=s;
 pill('pillPhone',s.phone.connected?'on':'','Phone');
 pill('pillLights',s.lights.connected?'on':'','Lights');
 pill('pillMac',s.mac.connected?'on':'','Mac');
 const pc=s.phone.connected&&s.phone.data?s.phone.data.camera:null;
 const mc=s.macCamera||{};
 if((pc&&pc.armed)||mc.armed)pill('pillCamera','armed','Camera ARMED');
 else if((pc&&pc.live)||mc.preview||mc.running)pill('pillCamera','on','Camera live');
 else pill('pillCamera','','Camera off');
 if(s.phone.connected){const d=s.phone.data||{};const b=d.battery||{};
  $('phone').innerHTML='<span class="ok">● Connected</span>'+kv([
   ['Battery',b.percent!=null?b.percent+'%'+(b.charging?' (charging)':''):''],
   ['CybermanWatch',d.version?('v'+d.version):''],
   ['Bridge',d.bridgeRunning?'running':'stopped'],
   ['Camera permission',d.cameraGranted?'granted':'not granted'],
   ['Phone API',d.api&&d.api.address?esc(d.api.address):'']])+details(d);
 }else $('phone').innerHTML='<span class="bad">Not connected</span> — '+esc(s.phone.reason);
 if(s.mac.connected){const d=s.mac.data||{};
  $('mac').innerHTML='<span class="ok">● Connected</span>'+kv([
   ['Agent',d.version?('v'+d.version):(d.name||'')],
   ['Host',d.hostname||d.host||''],
   ['Battery',d.battery!=null?esc(JSON.stringify(d.battery)):'']])+details(d);
 }else $('mac').innerHTML='<span class="bad">Not connected</span> — '+esc(s.mac.reason);
 if(s.lights.connected){const d=s.lights.data||{};const bulbs=d.bulbs||d.lights||[];
  let rows=[];
  if(Array.isArray(bulbs))bulbs.forEach((x,i)=>{rows.push(['Bulb '+(i+1),esc(typeof x==='string'?x:JSON.stringify(x))])});
  else if(d.state||d.message)rows.push(['State',esc(d.state||d.message)]);
  $('lights').innerHTML='<span class="ok">● Connected</span>'+(rows.length?kv(rows):'')+details(d);
 }else $('lights').innerHTML='<span class="bad">Not connected</span> — '+esc(s.lights.reason);
 renderPhoneCam(s);renderMacCam(s.macCamera);
 if(s.settings){if(!$('phoneHost').value)$('phoneHost').value=s.settings.phoneHost||'';
  if(!$('serverHost').value)$('serverHost').value=s.settings.serverHost||'';
  if(!$('macCameraDevice').value)$('macCameraDevice').value=s.settings.macCameraDevice;}
 const c=await j('/api/ui/clips');
 $('clips').innerHTML=c.clips.map((e,i)=>'<div class="clip">'+(i+1)+'. ['+esc(e.source)+'] '+esc(e.text.slice(0,120))+'</div>').join('')||'<div class="muted">No clips yet.</div>';
}
async function act(path,body){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path,body:body||{}})});log(r);refresh();return r}
function lights(a){act('/api/lights',{action:a})}
function playArtist(){act('/api/music',{action:'playSearch',query:$('artist').value})}
async function phonePhoto(front){$('photoOut').innerHTML='<div class="muted">Taking '+(front?'front':'rear')+' photo…</div>';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/photo',body:{format:'json',front:!!front}})});if(r.ok&&r.photoBase64){const src='data:image/jpeg;base64,'+r.photoBase64;const name='cyberman-'+(front?'front':'rear')+'-'+new Date().toISOString().replace(/[:.]/g,'-')+'.jpg';$('photoOut').innerHTML='<img class="frame" alt="Phone photo" src="'+src+'"><div><a class="save" download="'+name+'" href="'+src+'">Save photo (.jpg)</a></div>'}else{$('photoOut').innerHTML='';log(r)}}
async function readTexts(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/texts',body:{limit:5}})});if(r.ok&&r.messages){$('texts').innerHTML=r.messages.map(m=>'<div class="clip"><b>'+esc(m.from)+'</b> <span class="muted">'+esc(m.at)+'</span><br>'+esc(m.body)+'</div>').join('')||'No texts.'}else{log(r)}}
async function fetchPhoneClips(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/clips',body:{}})});log(r)}
function sendText(){if(confirm('Send text to '+$('textTo').value+'?'))act('/api/texts/send',{to:$('textTo').value,message:$('textMsg').value,confirmed:true})}
async function askSpark(){$('sparkOut').textContent='Asking Spark…';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark',body:{message:$('sparkMsg').value}})});if(!r.ok||!r.id){$('sparkOut').textContent='Error: '+(r.error||'no reply id');return}for(let i=0;i<24;i++){await new Promise(res=>setTimeout(res,5000));const p=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark/reply',body:{id:r.id}})});if(p.ready){$('sparkOut').textContent='Spark: '+p.text;return}$('sparkOut').textContent='Waiting for Spark… ('+((i+1)*5)+'s)'}$('sparkOut').textContent='No reply yet — it may still buzz your watch.'}
async function fetchMacClip(){const r=await j('/api/ui/mac/clipboard');$('macclip').textContent=r.ok?r.text:('Error: '+r.error);refresh()}
async function setMacClip(){log(await j('/api/ui/mac/clipboard',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({text:$('clipText').value})}));refresh()}
function sendPhoneClip(){act('/api/clipboard',{text:$('clipText').value})}
async function saveSettings(){const r=await j('/api/ui/settings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({phoneHost:$('phoneHost').value,phoneToken:$('phoneToken').value,macToken:$('macToken').value,serverHost:$('serverHost').value,macCameraDevice:parseInt($('macCameraDevice').value||'0',10)||0})});$('setMsg').textContent=r.ok?'Saved.':'Error: '+r.error;$('phoneToken').value='';$('macToken').value='';refresh()}
/* cameras */
function camStatusText(c){if(!c)return 'unknown';let t=c.armed?'🔴 ARMED':'⚪ off';if(c.live)t+=' · live';t+=' · '+(c.front?'front':'rear')+' · alerts '+(c.alertCount||0);if(c.lastMotionAtMs)t+=' · last motion '+new Date(c.lastMotionAtMs).toLocaleTimeString();if(c.lastError)t+=' · ⚠ '+c.lastError;if(c.lastAlertNote)t+=' · '+c.lastAlertNote;return t}
function renderPhoneCam(s){const el=$('phonecam');if(!s.phone.connected){el.innerHTML='<span class="bad">Phone not connected</span> — '+esc(s.phone.reason);return}const c=s.phone.data&&s.phone.data.camera;el.innerHTML=c?('<span class="'+(c.armed?'armedtxt':'ok')+'">'+esc(camStatusText(c))+'</span>'):'Update CybermanWatch to v2.0.0 for the security camera.'}
function renderMacCam(c){const el=$('maccam');if(!c){el.textContent='Checking…';return}let t=c.armed?'🔴 ARMED':'⚪ off';if(c.preview)t+=' · preview';if(c.running)t+=' · camera on';if(c.deviceName)t+=' · '+c.deviceName+' ['+c.deviceIndex+']';t+=' · alerts '+(c.alertCount||0);if(c.lastMotionAtMs)t+=' · last motion '+new Date(c.lastMotionAtMs).toLocaleTimeString();if(c.lastNote)t+=' · '+c.lastNote;el.innerHTML='<span class="'+(c.armed?'armedtxt':'ok')+'">'+esc(t)+'</span>'+(c.lastError?'<div class="bad">'+esc(c.lastError)+'</div>':'')}
async function phoneCam(path,body){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path,body:body||{}})});if(!r.ok)log(r);refresh();return r}
function phoneCamArm(front){phoneCam('/api/camera/arm',{front:!!front})}
function phoneCamDisarm(){phoneCam('/api/camera/disarm',{})}
let phoneLiveTimer=null;
async function phoneLive(on){if(!on){if(phoneLiveTimer)clearInterval(phoneLiveTimer);phoneLiveTimer=null;await phoneCam('/api/camera/stop',{});$('phonecamOut').innerHTML='';return}const r=await phoneCam('/api/camera/start',{front:false});if(!r.ok)return;if(phoneLiveTimer)clearInterval(phoneLiveTimer);const tick=async()=>{const f=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/camera/frame',body:{}})});if(f.ok&&f.frameBase64){const src='data:image/jpeg;base64,'+f.frameBase64;const name='phone-live-'+new Date().toISOString().replace(/[:.]/g,'-')+'.jpg';$('phonecamOut').innerHTML='<img class="frame" alt="Phone live view" src="'+src+'"><div><a class="save" download="'+name+'" href="'+src+'">Save snapshot (.jpg)</a></div>';if(f.camera)renderPhoneCam({phone:{connected:true,data:{camera:f.camera}}})}};tick();phoneLiveTimer=setInterval(tick,400)}
async function macCam(path,body){const r=await j(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body||{})});if(!r.ok&&r.error)log(r.error);renderMacCam(r.macCamera);refresh();return r}
function macCamArm(on){macCam('/api/ui/maccamera/arm',{on:!!on})}
let macPreviewTimer=null;
async function macPreview(on){if(!on){if(macPreviewTimer)clearInterval(macPreviewTimer);macPreviewTimer=null;await macCam('/api/ui/maccamera/preview',{on:false});$('maccamOut').innerHTML='';return}await macCam('/api/ui/maccamera/preview',{on:true});if(macPreviewTimer)clearInterval(macPreviewTimer);const tick=async()=>{const f=await j('/api/ui/maccamera/frame');if(f.ok&&f.frameBase64){$('maccamOut').innerHTML='<img class="frame" alt="Mac camera preview" src="data:image/jpeg;base64,'+f.frameBase64+'">'}renderMacCam(f.macCamera)};tick();macPreviewTimer=setInterval(tick,500)}
async function macSnapshot(){const r=await macCam('/api/ui/maccamera/snapshot',{});if(r.ok&&r.frameBase64){const a=document.createElement('a');a.download=r.name||'mac-snapshot.jpg';a.href='data:image/jpeg;base64,'+r.frameBase64;a.click();log('Saved on Mac: '+r.savedTo)}}
/* music player */
let np=null,npAt=0,npTrackKey='',lyricLines=null;
const PLAY_PATH='M8 5v14l11-7z',PAUSE_PATH='M7 5h3.6v14H7zM13.4 5H17v14h-3.6z';
function fmtMs(ms){if(ms==null||ms<0)return '';const s=Math.floor(ms/1000);return Math.floor(s/60)+':'+String(s%60).padStart(2,'0')}
function npPosition(){if(!np||np.positionMs==null)return null;let p=np.positionMs;if(np.playing)p+=Date.now()-npAt;if(np.durationMs)p=Math.min(p,np.durationMs);return p}
async function music(a){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music',body:{action:a}})});if(!r.ok)log(r);setTimeout(pollNowPlaying,700)}
async function setVolume(v){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music',body:{action:'setVolume',level:parseInt(v,10)}})});if(!r.ok)log(r)}
async function pollNowPlaying(){
 const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music/nowplaying',body:{}})});
 if(!r.ok||!r.nowPlaying)return;
 np=r.nowPlaying;npAt=Date.now();
 $('npTitle').textContent=np.title||(np.hasSession?'Unknown track':'Nothing playing');
 $('npArtist').textContent=np.artist||'—';
 $('npAlbum').textContent=[np.album,np.app].filter(Boolean).join(' · ');
 $('npPlayIcon').innerHTML='<path d="'+(np.playing?PAUSE_PATH:PLAY_PATH)+'"/>';
 if(np.artBase64)$('npArt').innerHTML='<img alt="Album art" src="data:image/jpeg;base64,'+np.artBase64+'">';
 if(np.volumePercent!=null&&document.activeElement!==$('npVol'))$('npVol').value=np.volumePercent;
 const key=(np.title||'')+'|'+(np.artist||'');
 if(key!==npTrackKey){npTrackKey=key;fetchLyrics()}
 renderProgress();
}
function renderProgress(){
 const p=npPosition();
 $('npPos').textContent=fmtMs(p)||'0:00';
 $('npDur').textContent=np&&np.durationMs?fmtMs(np.durationMs):'';
 $('npBar').style.width=(p!=null&&np&&np.durationMs)?(100*p/np.durationMs)+'%':'0%';
 highlightLyric(p);
}
async function fetchLyrics(){
 lyricLines=null;
 if(!np||!np.title||!np.artist){$('lyricBox').innerHTML='<span class="muted">No track metadata — lyrics need title + artist.</span>';return}
 $('lyricBox').innerHTML='<span class="muted">Looking up lyrics…</span>';
 const q='title='+encodeURIComponent(np.title)+'&artist='+encodeURIComponent(np.artist)+'&album='+encodeURIComponent(np.album||'')+'&duration='+encodeURIComponent(np.durationMs?Math.round(np.durationMs/1000):0);
 const r=await j('/api/ui/lyrics?'+q);
 const L=r.lyrics||{};
 if(!L.found){$('lyricBox').innerHTML='<span class="muted">'+esc(L.message||'No lyrics found for this track.')+'</span>';return}
 if(L.synced&&L.synced.length){lyricLines=L.synced;
  $('lyricBox').innerHTML=L.synced.map((l,i)=>'<div class="line" id="lyr'+i+'">'+esc(l.text||'♪')+'</div>').join('');
 }else if(L.plain){$('lyricBox').innerHTML='<pre>'+esc(L.plain)+'</pre>'}
 else $('lyricBox').innerHTML='<span class="muted">'+esc(L.message||'No lyrics found for this track.')+'</span>';
}
function highlightLyric(p){
 if(!lyricLines||p==null)return;
 let cur=-1;for(let i=0;i<lyricLines.length;i++){if(lyricLines[i].atMs<=p)cur=i;else break}
 lyricLines.forEach((l,i)=>{const el=$('lyr'+i);if(el)el.className='line'+(i===cur?' cur':'')});
 const el=$('lyr'+cur);
 if(el)el.scrollIntoView({block:'center',behavior:'smooth'});
}
refresh();setInterval(refresh,15000);
pollNowPlaying();setInterval(pollNowPlaying,5000);setInterval(renderProgress,1000);
</script></body></html>`
