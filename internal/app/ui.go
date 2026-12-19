package app

import (
	"strings"

	"cyberman-command-center/internal/version"
)

// Command Center web UI (version from version.Version via renderUI): strict 3-column equal grid matching
// Joseph's mockup — rows [Phone|Phone Security Camera|Mac Camera]
// [Music|Lights|Texts] [Clipboard|Spark|Mac Agent]
// [Settings|Live Activity|System Status], slim sidebar.
// Recent-alerts strips live inside the two camera cards (no separate alerts card); with scenic
// moon/mountains art + Connected Services, header tagline +
// SYSTEM ONLINE + clock, status strip Phone/Watch/Lights/Mac Agent. Every number is real status or shown as unknown; shuffle/
// repeat and Mac-agent Start are disabled with tooltips because no
// real action backs them. All v1.3 controls keep working.

const uiHTML = `<!doctype html><html><head><meta charset="utf-8">
<title>Cyberman Command Center</title><link rel="icon" type="image/png" href="/favicon.png"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>
:root{--bg:#050a10;--panel:#0a1420;--card:#0c1622;--card2:#08111b;--edge:#1d3448;--edge2:#2a4a63;--teal:#2ce8d5;--teal-dim:#159e8f;--silver:#e2ecf4;--muted:#8ba3b8;--red:#ff6b5e;--amber:#ffb35c;--green:#3ddc84}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;color:var(--silver);font:15px -apple-system,Helvetica,Arial,sans-serif;background:radial-gradient(1000px 520px at 12% -8%,rgba(44,232,213,.13),transparent 60%),radial-gradient(900px 520px at 96% -4%,rgba(64,120,255,.11),transparent 60%),linear-gradient(180deg,#08111b,var(--bg));min-height:100vh}
svg.ic{width:19px;height:19px;fill:none;stroke:currentColor;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round;flex:0 0 auto;vertical-align:-4px}
svg.ic.fill{fill:currentColor;stroke:none}
/* top bar */
.topbar{display:flex;align-items:center;gap:16px;padding:10px 20px;border-bottom:1px solid var(--edge);background:linear-gradient(180deg,rgba(13,26,40,.92),rgba(8,17,27,.92));position:sticky;top:0;z-index:30;flex-wrap:wrap}
.brand{display:flex;align-items:center;gap:13px;min-width:0}
.logo{width:44px;height:44px;flex:0 0 auto;filter:drop-shadow(0 0 10px rgba(44,232,213,.55))}
.brand h1{margin:0;font-size:22px;line-height:1.02;letter-spacing:1.5px;font-weight:800}
.brand h1 .l1{color:#f2f7fb}.brand h1 .l2{color:var(--teal)}
.verbadge{border:1px solid rgba(44,232,213,.55);color:var(--teal);border-radius:999px;padding:3px 10px;font-size:13px;font-weight:700;white-space:nowrap;background:rgba(44,232,213,.08)}
.tagline{color:var(--muted);border-left:1px solid var(--edge2);padding-left:18px;font-size:14.5px;white-space:nowrap}
.topright{margin-left:auto;display:flex;align-items:center;gap:16px;flex-wrap:wrap}
.syspill{display:inline-flex;align-items:center;gap:8px;border:1px solid rgba(61,220,132,.65);color:#b9f4d2;border-radius:999px;padding:7px 16px;font-size:13px;font-weight:700;letter-spacing:1.2px;background:rgba(61,220,132,.08)}
.syspill.partial{border-color:rgba(255,179,92,.7);color:#ffe1ba;background:rgba(255,179,92,.08)}
.syspill.off{border-color:rgba(255,107,94,.7);color:#ffd9d4;background:rgba(255,107,94,.08)}
.syspill .dot{width:9px;height:9px;border-radius:50%;background:var(--green);box-shadow:0 0 9px var(--green)}
.syspill.partial .dot{background:var(--amber);box-shadow:0 0 9px var(--amber)}
.syspill.off .dot{background:var(--red);box-shadow:0 0 9px var(--red)}
.clock{color:var(--silver);font-size:14.5px;white-space:nowrap}
.iconbtn{background:none;border:1px solid transparent;color:var(--muted);padding:6px;border-radius:10px;cursor:pointer;margin:0}
.iconbtn:hover{color:var(--teal);border-color:var(--edge2);background:rgba(44,232,213,.07);box-shadow:none}
/* layout */
.layout{display:flex;align-items:stretch}
.sidebar{width:178px;flex:0 0 178px;border-right:1px solid var(--edge);background:linear-gradient(180deg,rgba(10,20,32,.75),rgba(6,12,20,.9));display:flex;flex-direction:column;position:sticky;top:65px;height:calc(100vh - 65px);overflow-y:auto}
.nav{padding:12px 10px 6px;display:flex;flex-direction:column;gap:3px}
.nav a{display:flex;align-items:center;gap:11px;color:var(--silver);text-decoration:none;padding:6px 12px;border-radius:11px;font-size:15px;border:1px solid transparent}
.nav a:hover{background:rgba(44,232,213,.06)}
.nav a.active{background:linear-gradient(90deg,rgba(44,232,213,.2),rgba(44,232,213,.05));border-color:rgba(44,232,213,.55);color:#eafffb;box-shadow:0 0 14px rgba(44,232,213,.18)}
.nav a.active svg.ic{color:var(--teal)}
.nav .sep{height:1px;background:var(--edge);margin:7px 4px}
.scenic{margin-top:auto;position:relative;min-height:130px;flex:1 1 auto;overflow:hidden;background:linear-gradient(180deg,transparent 0%,rgba(10,40,60,.55) 45%,rgba(4,16,28,.95) 100%)}
.scenic .moon{position:absolute;left:44px;top:26px;width:44px;height:44px;border-radius:50%;background:radial-gradient(circle at 38% 35%,#eafcff,#7fd8e8 55%,#2b7d96);box-shadow:0 0 34px 12px rgba(96,205,235,.45)}
.scenic svg{position:absolute;left:0;right:0;bottom:0;width:100%;height:118px}
.services{padding:9px 16px 11px;flex:0 0 auto;border-top:1px solid var(--edge);font-size:13.5px}
.services .ver{color:var(--muted);margin-bottom:9px}
.services .svc{display:flex;align-items:center;gap:8px;padding:2.5px 0;color:var(--silver)}
.services .svc .st{margin-left:auto;font-weight:700}
.services .dot{width:8px;height:8px;border-radius:50%;background:#4a5a6c;flex:0 0 auto}
.services .dot.on{background:var(--green);box-shadow:0 0 7px var(--green)}
.services .dot.warn{background:var(--amber);box-shadow:0 0 7px var(--amber)}
.ok{color:var(--teal)}.good{color:var(--green)}.bad{color:#ff9d7a}.warn{color:var(--amber)}.muted{color:var(--muted)}
main{flex:1;min-width:0;padding:12px 14px 20px;max-width:1500px;margin:0 auto;width:100%}
/* status strip */
.strip{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:12px;margin-bottom:13px}
.strip .scard{display:flex;align-items:center;gap:10px;background:linear-gradient(165deg,rgba(44,232,213,.05),transparent 55%),linear-gradient(165deg,var(--card),var(--card2));border:1px solid var(--edge);border-radius:14px;padding:10px 14px;min-width:0;box-shadow:0 6px 18px rgba(0,0,0,.3)}
.strip .scard>svg.ic{width:24px;height:24px;color:var(--teal)}
.strip .t{font-weight:650;font-size:15.5px;white-space:nowrap}
.strip .s{font-size:13px;display:flex;align-items:center;gap:6px;white-space:nowrap}
.strip .s .dot{width:8px;height:8px;border-radius:50%;background:#4a5a6c}
.strip .s.on{color:var(--green)}.strip .s.on .dot{background:var(--green);box-shadow:0 0 7px var(--green)}
.strip .s.warn{color:var(--amber)}.strip .s.warn .dot{background:var(--amber);box-shadow:0 0 7px var(--amber)}
.strip .s.off{color:#ff9d7a}.strip .s.off .dot{background:var(--red)}
.strip .right{margin-left:auto;text-align:right;color:var(--muted);font-size:13px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.batt{display:inline-block;width:30px;height:15px;border:1.6px solid var(--muted);border-radius:4px;position:relative;vertical-align:-2px}
.batt:after{content:"";position:absolute;right:-5px;top:3px;width:3px;height:7px;background:var(--muted);border-radius:2px}
.batt i{position:absolute;left:1.5px;top:1.5px;bottom:1.5px;border-radius:2px;background:var(--green)}
/* cards: strict 3-column equal grid matching Joseph's mockup rows
   [Phone|PhoneCam|MacCam][Music|Lights|Texts]
   [Clipboard|Spark|MacAgent][Settings|Activity|System] */
.grid3{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;align-items:stretch}
.grid3>.card{display:flex;flex-direction:column}
.grid3>.card .note{margin-top:auto;padding-top:8px}
@media(max-width:1100px){.grid3{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:720px){.grid3{grid-template-columns:minmax(0,1fr)}}
.serverrow{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);gap:12px;margin-top:12px;align-items:stretch}
.serverrow>.card{display:flex;flex-direction:column}
.serverrow>.card .note{margin-top:auto;padding-top:8px}
@media(max-width:1100px){.serverrow{grid-template-columns:minmax(0,1fr)}}
.filelist{max-height:300px;overflow-y:auto;overflow-x:hidden;margin-top:8px;max-width:100%}
.filerow{display:grid;grid-template-columns:auto minmax(0,1fr) auto;align-items:center;gap:10px;padding:6px 0;border-bottom:1px solid rgba(44,232,213,.08);max-width:100%}
.filerow img{width:64px;height:48px;object-fit:cover;border-radius:8px;border:1px solid var(--edge)}
.filerow .ftext{min-width:0}
.filerow .fname{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.filerow .fmeta{display:block;color:var(--muted);font-size:12.5px;overflow-wrap:anywhere}
.filerow a.save{margin-top:0;white-space:nowrap;flex:0 0 auto}
.uploadrow{display:flex;flex-wrap:wrap;gap:8px;align-items:stretch;margin-top:12px;max-width:100%}
.chooselabel{flex:1 1 180px;min-width:0;display:flex;align-items:center;gap:8px;border:1px dashed rgba(44,232,213,.55);border-radius:11px;padding:8px 13px;color:var(--teal);cursor:pointer;font-size:14px;background:rgba(44,232,213,.05)}
.chooselabel:hover{background:rgba(44,232,213,.14)}
.chooselabel .chosen{color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0}
.chooselabel input[type=file]{display:none}
.uploadrow button{flex:0 0 auto;margin:0}
.card{overflow:hidden}
.strip .t,.strip .s{overflow:hidden;text-overflow:ellipsis;min-width:0}
@media(max-width:1100px){.strip{grid-template-columns:repeat(3,minmax(0,1fr))}}
@media(max-width:720px){.strip{grid-template-columns:repeat(2,minmax(0,1fr))}}
.card{background:linear-gradient(165deg,rgba(44,232,213,.035),transparent 45%),linear-gradient(165deg,var(--card),var(--card2));border:1px solid var(--edge);border-radius:14px;padding:12px 14px;box-shadow:0 10px 28px rgba(0,0,0,.38);min-width:0;scroll-margin-top:100px}
.card.cam{border-color:rgba(44,232,213,.38)}
.card h2{margin:0 0 10px;font-size:13.5px;letter-spacing:2.2px;color:var(--silver);display:flex;align-items:center;gap:9px;font-weight:700}
.card h2 svg.ic{color:var(--teal)}
.card h2 .sp{flex:1}
.card h2 .hstat{letter-spacing:0;font-size:12.5px;color:var(--muted);font-weight:500;display:flex;align-items:center;gap:6px}
.card h2 .hstat .dot{width:8px;height:8px;border-radius:50%;background:#4a5a6c}
.card h2 .hstat.armed{color:var(--red);font-weight:700}
.card h2 .hstat.armed .dot{background:var(--red);box-shadow:0 0 8px var(--red);animation:pulse 1.4s infinite}
@keyframes pulse{50%{opacity:.35}}
.pillok{border:1px solid rgba(61,220,132,.6);color:#b9f4d2;border-radius:999px;padding:3px 11px;font-size:12px;letter-spacing:.4px}
.pilloff{border:1px solid rgba(255,157,122,.55);color:#ffc4ae;border-radius:999px;padding:3px 11px;font-size:12px;letter-spacing:.4px}
button{background:linear-gradient(180deg,rgba(44,232,213,.13),rgba(44,232,213,.04));color:var(--teal);border:1px solid rgba(44,232,213,.55);border-radius:11px;padding:8px 13px;margin:3px;cursor:pointer;font-size:14px;transition:all .15s;display:inline-flex;align-items:center;gap:7px;justify-content:center}
button:hover:not(:disabled){background:rgba(44,232,213,.22);box-shadow:0 0 12px rgba(44,232,213,.3)}
button:disabled{opacity:.38;cursor:not-allowed}
button.danger{color:#ffb3aa;border-color:rgba(255,107,94,.65);background:linear-gradient(180deg,rgba(255,107,94,.17),rgba(255,107,94,.05))}
button.wide{width:calc(100% - 6px)}
.btnrow{display:flex;flex-wrap:wrap}
.btnrow button{flex:1}.btnrow a.save{flex:1;justify-content:center;margin:3px}
input{background:#08111b;color:var(--silver);border:1px solid var(--edge);border-radius:10px;padding:8px 11px;width:100%;margin:4px 0;font-size:14px}
input:focus{outline:none;border-color:var(--teal);box-shadow:0 0 0 3px rgba(44,232,213,.18)}
label.fl{display:block;color:var(--muted);font-size:12px;letter-spacing:.6px;margin:7px 0 1px}
pre{white-space:pre-wrap;word-break:break-word;font:12px ui-monospace,Menlo,monospace;color:var(--muted)}
details{margin-top:9px}summary{cursor:pointer;color:var(--muted);font-size:13px;padding:5px 2px}
.clip{border-top:1px solid var(--edge);padding:8px 0;font-size:14px}
.replybtn{padding:3px 14px;font-size:13px;margin:4px 0 2px}.replyreason{font-size:12.5px;margin-left:8px}.replybar{display:none;align-items:center;gap:8px;margin:6px 0;color:var(--teal);font-size:13.5px}.replybar.on{display:flex}.replybar button{padding:3px 12px;font-size:13px}
.kv{display:grid;grid-template-columns:auto 1fr;gap:4px 16px;font-size:14px;margin:4px 0}
.kv b{color:var(--muted);font-weight:500;white-space:nowrap}
.kv span{text-align:right;min-width:0;overflow-wrap:anywhere;word-break:break-word}
a.save{color:var(--teal);border:1px solid rgba(44,232,213,.6);border-radius:11px;padding:8px 14px;text-decoration:none;display:inline-flex;gap:7px;align-items:center;margin-top:8px;background:rgba(44,232,213,.08)}
img.frame{max-width:100%;border-radius:13px;margin-top:10px;border:1px solid var(--edge)}
.note{color:var(--muted);font-size:13px;margin-top:9px;line-height:1.45}
/* phone card */
.phonerow{display:flex;gap:16px;align-items:flex-start}
.phoneart{width:58px;height:110px;flex:0 0 auto;border:2.5px solid #33475e;border-radius:15px;position:relative;overflow:hidden;background:linear-gradient(180deg,#1b2f5e 0%,#5a3d7a 34%,#c65d63 55%,#e88a5a 68%,#20303f 69%,#101c28 100%);box-shadow:0 8px 20px rgba(0,0,0,.5)}
.phoneart:before{content:"";position:absolute;left:50%;top:6px;transform:translateX(-50%);width:26px;height:7px;border-radius:99px;background:#0a0f16}
.phoneart:after{content:"";position:absolute;left:0;right:0;bottom:0;height:44px;background:linear-gradient(160deg,transparent 30%,rgba(6,14,22,.92) 31%),linear-gradient(200deg,transparent 55%,rgba(6,14,22,.85) 56%)}
.phonerow .kv{flex:1}
/* camera preview */
.preview{position:relative;border-radius:12px;overflow:hidden;border:1px solid var(--edge);background:radial-gradient(420px 200px at 70% 20%,rgba(120,160,200,.16),transparent 60%),linear-gradient(165deg,#16222f,#0a121c);min-height:118px;display:flex;align-items:center;justify-content:center;margin-bottom:11px}
.preview img{width:100%;max-height:168px;object-fit:cover;display:block}
.preview .ph{color:var(--muted);text-align:center;padding:26px 16px;font-size:14px}
.preview .ph svg.ic{width:38px;height:38px;color:#3d5a72;display:block;margin:0 auto 9px}
.livebadge{position:absolute;top:10px;right:10px;display:none;align-items:center;gap:6px;background:rgba(6,20,16,.78);border:1px solid rgba(61,220,132,.7);color:#b9f4d2;border-radius:999px;padding:3px 11px;font-size:12px;font-weight:700;letter-spacing:1px}
.livebadge .dot{width:8px;height:8px;border-radius:50%;background:var(--green);box-shadow:0 0 8px var(--green);animation:pulse 1.4s infinite}
.preview.live .livebadge{display:inline-flex}
.preview .stamp{position:absolute;left:10px;bottom:9px;color:#dbe7f2;font-size:12.5px;text-shadow:0 1px 4px #000;display:none}
.preview.live .stamp{display:block}
.armedtxt{color:var(--red);font-weight:700}
/* music player */
.player{display:flex;gap:16px;align-items:center}
.art{width:86px;height:86px;border-radius:14px;flex:0 0 auto;border:1px solid var(--edge);background:radial-gradient(circle at 50% 42%,rgba(44,232,213,.28),transparent 55%),linear-gradient(160deg,#1a2838,#0c141f);display:flex;align-items:center;justify-content:center;overflow:hidden}
.art img{width:100%;height:100%;object-fit:cover}
.track{min-width:0;flex:1}
.track .artist{color:var(--silver);font-size:15px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.track .title{font-size:17px;font-weight:650;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.track .album{color:var(--muted);font-size:13px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.progress{height:7px;border-radius:99px;background:#1c2a3a;margin:11px 0 4px;overflow:hidden}
.progress>div{height:100%;width:0;border-radius:99px;background:linear-gradient(90deg,var(--teal-dim),var(--teal));box-shadow:0 0 10px rgba(44,232,213,.7);transition:width .6s linear}
.times{display:flex;justify-content:space-between;color:var(--muted);font-size:12.5px}
.transport{display:flex;align-items:center;justify-content:center;gap:15px;margin:7px 0 1px}
.round{width:48px;height:48px;border-radius:50%;padding:0}
.round.big{width:64px;height:64px;background:radial-gradient(circle at 35% 30%,rgba(44,232,213,.4),rgba(44,232,213,.12));box-shadow:0 0 20px rgba(44,232,213,.35)}
.round svg{width:24px;height:24px;fill:var(--teal)}
.round.big svg{width:32px;height:32px}
.transport .mini{background:none;border:none;color:var(--muted);padding:8px;margin:0}
.transport .mini svg{width:21px;height:21px}
.volrow{display:flex;align-items:center;gap:10px;margin-top:8px;color:var(--muted)}
.volrow input[type=range]{flex:1;accent-color:var(--teal);padding:0;margin:0}
.volrow .pct{width:44px;text-align:right;font-size:13.5px}
.artistrow{display:flex;gap:8px;align-items:center}
.artistrow input{flex:1}
/* website video (v1.8.9) */
.videorow{border-top:1px solid var(--edge);margin-top:10px;padding-top:9px;min-width:0}
.videohead{display:flex;gap:8px;align-items:baseline;min-width:0}
.videohead .vtitle{font-size:11.5px;letter-spacing:2.4px;color:var(--muted);flex:0 0 auto}
#videoStatus{font-size:13px;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.videobtns{display:flex;flex-wrap:wrap;gap:6px;align-items:center;margin-top:7px}
.videobtns .vlabel{font-size:12.5px;color:var(--muted);flex:0 0 auto}
.videobtns button{flex:1 1 52px;min-width:0;padding:7px 4px;margin:0;font-size:13px;white-space:nowrap}
.musiccols{display:block}
.musicmain{min-width:0}
.lyrics{border-top:1px solid var(--edge);padding-top:8px;margin-top:9px;min-width:0}

.lyrics h3{margin:0 0 7px;font-size:11.5px;letter-spacing:2.4px;color:var(--muted)}
.lyricbox{max-height:118px;overflow-y:auto;padding-right:6px;font-size:14.5px;line-height:1.55}
.lyricbox .line{color:var(--muted);padding:1px 6px;border-radius:6px}
.lyricbox .line.cur{color:#eafffb;background:rgba(44,232,213,.16);font-weight:650}
.lyricbox pre{font:14px -apple-system,Helvetica,Arial,sans-serif;color:var(--silver)}
/* lights */
.lightrow{display:flex;gap:18px;align-items:center}
.bulb{width:64px;height:84px;flex:0 0 auto;position:relative;display:flex;align-items:flex-start;justify-content:center}
.bulb .glass{width:50px;height:58px;border-radius:50% 50% 46% 46%/58% 58% 42% 42%;background:radial-gradient(circle at 42% 34%,#fffbe8,#ffe9a3 42%,#f5b94e 78%,#b97a24);box-shadow:0 0 42px 14px rgba(255,196,86,.5);transition:all .4s}
.bulb .base{position:absolute;bottom:2px;left:50%;transform:translateX(-50%);width:26px;height:24px;border-radius:4px;background:repeating-linear-gradient(180deg,#8fa5b8 0 4px,#5b7186 4px 8px)}
.bulb.off .glass{background:radial-gradient(circle at 42% 34%,#5a6b7c,#39485a 60%,#232f3e);box-shadow:none}
.lightmeta{flex:1;min-width:0}
.lightmeta .name{font-size:16px;font-weight:650}
.lightmeta .state{color:var(--teal);margin:3px 0 10px}
.brightrow{display:flex;align-items:center;gap:10px;color:var(--muted)}
.brightrow input[type=range]{flex:1;accent-color:var(--teal);padding:0;margin:0}
.scene-grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:8px;margin-top:13px}
.scene-grid button{flex-direction:column;gap:4px;padding:9px 4px;margin:0;font-size:13.5px;border-radius:13px}
.scene-grid button svg.ic{width:21px;height:21px}
/* mac agent */
.laptop{width:104px;height:74px;flex:0 0 auto;position:relative}
.laptop .screen{position:absolute;left:8px;right:8px;top:0;height:60px;border:2.5px solid #33475e;border-radius:8px;background:radial-gradient(90px 46px at 50% 88%,rgba(96,205,235,.75),transparent 65%),linear-gradient(180deg,#0d2a4a,#07182e);display:flex;align-items:center;justify-content:center;color:#dbe7f2}
.laptop .screen svg{width:24px;height:24px;fill:#e8f2f8}
.laptop .deck{position:absolute;left:0;right:0;bottom:4px;height:9px;border-radius:3px 3px 9px 9px;background:linear-gradient(180deg,#5b7186,#33475e)}
/* activity + system */
.activity{list-style:none;margin:0;padding:0;max-height:158px;flex:1;overflow-y:auto}
.activity li{display:flex;gap:11px;padding:7px 0;border-bottom:1px solid rgba(29,52,72,.6);font-size:14px;align-items:flex-start}
.activity li:last-child{border-bottom:none}
.activity .when{color:var(--muted);font-size:12.5px;white-space:nowrap;padding-top:2px;width:64px;flex:0 0 auto}
.activity svg.ic{width:17px;height:17px;color:var(--teal);margin-top:1px}
.gauges{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:8px;margin-bottom:13px}
.gauge{text-align:center;min-width:0}
.gauge .ring{position:relative;width:64px;height:64px;margin:0 auto}
.gauge svg{width:64px;height:64px;transform:rotate(-90deg);display:block}
.gauge .trackc{fill:none;stroke:#1c2a3a;stroke-width:7}
.gauge .valc{fill:none;stroke:var(--teal);stroke-width:7;stroke-linecap:round;transition:stroke-dashoffset .7s;filter:drop-shadow(0 0 5px rgba(44,232,213,.55))}
.gauge .ctr{position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:1px}
.gauge .lab{font-size:11px;color:var(--muted);letter-spacing:1px}
.gauge .num{font-size:16px;font-weight:700;line-height:1.1}
.gauge .sub{font-size:12px;color:var(--muted);margin-top:5px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
@media(max-width:1280px){.verbadge{border:1px solid rgba(44,232,213,.55);color:var(--teal);border-radius:999px;padding:3px 10px;font-size:13px;font-weight:700;white-space:nowrap;background:rgba(44,232,213,.08)}
.tagline{display:none}}
@media(max-width:1020px){.strip{grid-template-columns:repeat(3,minmax(0,1fr))}.strip .scard{padding:9px 12px}}
@media(max-width:820px){.sidebar{display:none}main{padding:12px}}
@media(max-width:560px){.strip{grid-template-columns:minmax(0,1fr)}}
/* Recent alerts integrated into the Phone/Mac camera cards:
   thumbnail strip at the bottom of each card + View all history
   overlay. No separate Camera Alerts card. */
.recentalerts{border-top:1px solid var(--edge);margin-top:12px;padding-top:10px}
.rahead{display:flex;align-items:center;justify-content:space-between;gap:10px;margin-bottom:8px}
button.raheadbtn{margin:0;padding:5px 14px;border-radius:999px;font-size:12.5px;letter-spacing:1.6px;font-weight:700;text-transform:uppercase}
.camstatusrow{display:flex;align-items:center;gap:8px;margin:2px 0 8px}
.camstatus{flex:1;min-width:0;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
button.camdetailsbtn{margin:0;padding:5px 14px;border-radius:999px;font-size:13px;flex:0 0 auto}
.camdetails{border:1px solid var(--edge);border-radius:10px;padding:9px 11px;margin:0 0 9px;font-size:13px;color:var(--muted);line-height:1.55;overflow-wrap:anywhere}
.camdetails[hidden]{display:none}
.segrow{display:flex;align-items:center;gap:6px;margin:2px 0 6px}
.seglabel{color:var(--muted);font-size:13px;font-weight:600;flex:0 0 auto}
button.segbtn{flex:1;margin:0;padding:6px 4px;border-radius:999px;font-size:13.5px}
button.segbtn.on{background:var(--teal);color:#04211c;border-color:var(--teal);font-weight:700;box-shadow:0 0 12px rgba(44,232,213,.35)}
.camdetails b{color:var(--silver);font-weight:600}
.raviewall{margin:0;padding:5px 14px;border-radius:999px;font-size:13px}
.rastrip{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px}
.rastrip .muted{grid-column:1/-1;font-size:13px}
.rathumb{padding:0;margin:0;display:block;width:100%;border-radius:10px;overflow:hidden;text-align:left;background:rgba(44,232,213,.04)}
.rathumb:hover{border-color:rgba(44,232,213,.6);box-shadow:0 0 10px rgba(44,232,213,.25)}
.rathumb img{width:100%;height:62px;object-fit:cover;display:block;background:#04101c}
.rathumb{position:relative}
.rathumb span{display:block;padding:4px 6px;font-size:11.5px;color:var(--teal);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.rathumb .nothumb{height:62px;display:flex;align-items:center;justify-content:center;font-size:24px;color:var(--teal);background:#04101c;padding:0}
.alertitem{position:relative}
.alertitem .nothumb{height:104px;display:flex;align-items:center;justify-content:center;font-size:34px;color:var(--teal);background:#04101c}
.videobadge{position:absolute;top:6px;right:6px;background:rgba(2,10,16,.82);border:1px solid rgba(44,232,213,.65);color:#eafffb;border-radius:999px;padding:2px 9px;font-size:11.5px;font-weight:700;line-height:1.35;pointer-events:none}
.rathumb .videobadge{display:inline-block}
.ahist{position:fixed;inset:0;background:rgba(2,6,11,.92);z-index:70;display:none;padding:22px;overflow-y:auto}
.ahist.open{display:block}
.ahistinner{max-width:980px;margin:24px auto;background:linear-gradient(165deg,var(--card),var(--card2));border:1px solid rgba(44,232,213,.45);border-radius:16px;padding:18px 20px;box-shadow:0 18px 60px rgba(0,0,0,.7)}
.ahisthead{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
.ahisthead h2{margin:0;font-size:20px;letter-spacing:.5px}
.ahisthead .sp{flex:1}
.ahisthead button{border-radius:999px;padding:7px 20px;font-weight:700}
.alertgrid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin-top:16px}
.alertitem{border:1px solid var(--edge2);border-radius:12px;overflow:hidden;background:rgba(44,232,213,.03);cursor:pointer;text-align:left;padding:0;margin:0;display:block;width:100%}
.alertitem:hover{border-color:rgba(44,232,213,.6);box-shadow:0 0 12px rgba(44,232,213,.25)}
.alertitem img{width:100%;height:104px;object-fit:cover;display:block;background:#04101c}
.alertitem .ameta{display:block;padding:7px 9px;line-height:1.45}
.alertitem .atime{display:block;color:var(--teal);font-size:13px}
.alertitem .asize{display:block;color:var(--muted);font-size:12px}
.alertwrap{display:flex;flex-direction:column;gap:6px}
.alertdel{border-radius:999px;padding:5px 14px;font-size:12.5px;font-weight:700;color:#ffb4a2;border-color:rgba(255,140,110,.55)}
.alertdel:hover{border-color:rgba(255,140,110,.9);box-shadow:0 0 10px rgba(255,120,90,.3)}
.alertdel:disabled{opacity:.5;cursor:wait}
#alertLightboxDelete{color:#ffb4a2;border-color:rgba(255,140,110,.55)}
.alertpager{display:flex;align-items:center;gap:8px;margin-top:14px;flex-wrap:wrap}
.alertpager .muted{font-size:13px}
@media(max-width:760px){.alertgrid{grid-template-columns:repeat(2,minmax(0,1fr))}.ahist{padding:12px}.ahistinner{margin:8px auto;padding:14px}}
.lightbox{position:fixed;inset:0;background:rgba(2,6,11,.92);z-index:80;display:none;align-items:center;justify-content:center;padding:22px}
.lightbox.open{display:flex}
.lightbox .lbinner{max-width:min(1100px,96vw);text-align:center}
.lightbox img,.lightbox video{max-width:96vw;max-height:78vh;border-radius:12px;border:1px solid var(--edge2);box-shadow:0 18px 60px rgba(0,0,0,.7);background:#000}
.lightbox .lbcap{color:var(--silver);margin:12px 0 6px;font-size:14px;overflow-wrap:anywhere}
.lbnav{display:flex;align-items:center;justify-content:center;gap:14px;margin:8px 0}
.lbnav button{min-width:118px}
.lbnav button:disabled{opacity:.35;cursor:default}
.lbcount{color:var(--silver);font-size:14px;min-width:64px}
</style></head><body>
<svg width="0" height="0" style="position:absolute" aria-hidden="true">
<symbol id="i-home" viewBox="0 0 24 24"><path d="M3 11.5 12 4l9 7.5"/><path d="M5.5 9.5V20h13V9.5"/><path d="M9.5 20v-5h5v5"/></symbol>
<symbol id="i-phone" viewBox="0 0 24 24"><rect x="7" y="2.5" width="10" height="19" rx="2.5"/><path d="M10.5 18.8h3"/></symbol>
<symbol id="i-camera" viewBox="0 0 24 24"><path d="M4 8h3l2-2.5h6L17 8h3v11H4z"/><circle cx="12" cy="13.5" r="3.6"/></symbol>
<symbol id="i-bulb" viewBox="0 0 24 24"><path d="M9 18h6M10 21h4"/><path d="M12 3a6 6 0 0 1 3.5 10.9c-.7.5-1 1.2-1.1 2.1H9.6c-.1-.9-.4-1.6-1.1-2.1A6 6 0 0 1 12 3z"/></symbol>
<symbol id="i-music" viewBox="0 0 24 24"><path d="M9 18V6l10-2v11.5"/><circle cx="6.5" cy="18" r="2.8"/><circle cx="16.5" cy="15.5" r="2.8"/></symbol>
<symbol id="i-chat" viewBox="0 0 24 24"><path d="M4 5h16v11H9l-5 4z"/></symbol>
<symbol id="i-clip" viewBox="0 0 24 24"><rect x="6" y="4.5" width="12" height="17" rx="2"/><rect x="9" y="2.5" width="6" height="4" rx="1.2"/></symbol>
<symbol id="i-bolt" viewBox="0 0 24 24"><path d="M13 2 4.5 13.5H11L9.5 22 19 10h-6.5z"/></symbol>
<symbol id="i-laptop" viewBox="0 0 24 24"><rect x="5" y="4.5" width="14" height="11" rx="1.8"/><path d="M2.5 19.5h19l-1.6-2.5H4.1z"/></symbol>
<symbol id="i-gear" viewBox="0 0 24 24"><circle cx="12" cy="12" r="3.2"/><path d="M12 2.8v3M12 18.2v3M2.8 12h3M18.2 12h3M5.5 5.5l2.1 2.1M16.4 16.4l2.1 2.1M18.5 5.5l-2.1 2.1M7.6 16.4l-2.1 2.1"/></symbol>
<symbol id="i-info" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9.2"/><path d="M12 11v5.5M12 7.6v.2"/></symbol>
<symbol id="i-watch" viewBox="0 0 24 24"><rect x="7" y="6.5" width="10" height="11" rx="3"/><path d="M9.5 6.5 10 2.8h4l.5 3.7M9.5 17.5l.5 3.7h4l.5-3.7M17.2 10h1.6"/></symbol>
<symbol id="i-ring" viewBox="0 0 24 24"><path d="M5 4h4l1.5 4.5L8 10a13 13 0 0 0 6 6l1.5-2.5L20 15v4a2 2 0 0 1-2.2 2A17.5 17.5 0 0 1 3 6.2 2 2 0 0 1 5 4z"/></symbol>
<symbol id="i-battery" viewBox="0 0 24 24"><rect x="2.5" y="8" width="17" height="9" rx="2"/><path d="M22 11v3M6 11v3M9.5 11v3M13 11v3"/></symbol>
<symbol id="i-play" viewBox="0 0 24 24"><path d="M7 4.5v15l13-7.5z"/></symbol>
<symbol id="i-stop" viewBox="0 0 24 24"><rect x="6" y="6" width="12" height="12" rx="1.5"/></symbol>
<symbol id="i-save" viewBox="0 0 24 24"><path d="M5 3.5h11L20.5 8v12.5h-15z"/><path d="M8 3.5v5h8v-5M8 20.5v-7h8v7"/></symbol>
<symbol id="i-power" viewBox="0 0 24 24"><path d="M12 3v8"/><path d="M6.3 6.5a8 8 0 1 0 11.4 0"/></symbol>
<symbol id="i-film" viewBox="0 0 24 24"><rect x="3.5" y="5" width="17" height="14" rx="2"/><path d="M7.5 5v14M16.5 5v14M3.5 9.5h4M3.5 14.5h4M16.5 9.5h4M16.5 14.5h4"/></symbol>
<symbol id="i-moon" viewBox="0 0 24 24"><path d="M20 14.5A8.5 8.5 0 1 1 9.5 4a7 7 0 0 0 10.5 10.5z"/></symbol>
<symbol id="i-target" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1.2"/></symbol>
<symbol id="i-sunrise" viewBox="0 0 24 24"><path d="M6 18a6 6 0 0 1 12 0"/><path d="M12 6V3M4.9 9.9 3 8M19.1 9.9 21 8M2.5 21h19M2.5 17.5h2M19.5 17.5h2"/></symbol>
<symbol id="i-party" viewBox="0 0 24 24"><path d="M5 3.5h14l-7 8.5z"/><path d="M12 12v7M8 21h8M17.5 3.5 19 2"/></symbol>
<symbol id="i-activity" viewBox="0 0 24 24"><path d="M3 12h4l2.5-6 4 11L16 12h5"/></symbol>
<symbol id="i-server" viewBox="0 0 24 24"><rect x="3.5" y="4" width="17" height="7" rx="2"/><rect x="3.5" y="13.5" width="17" height="7" rx="2"/><path d="M7 7.5h.2M7 17h.2"/></symbol>
<symbol id="i-sun" viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2.5v2.5M12 19v2.5M2.5 12H5M19 12h2.5M5 5l1.8 1.8M17.2 17.2 19 19M19 5l-1.8 1.8M6.8 17.2 5 19"/></symbol>
<symbol id="i-vol" viewBox="0 0 24 24"><path d="M4 9.5v5h3.5L13 19V5L7.5 9.5z"/><path d="M16.5 9a4.5 4.5 0 0 1 0 6M19 6.5a8 8 0 0 1 0 11"/></symbol>
<symbol id="i-shuffle" viewBox="0 0 24 24"><path d="M3 6h4l10 12h4M3 18h4l2.5-3M14.5 9 17 6h4M18.5 3.5 21 6l-2.5 2.5M18.5 15.5 21 18l-2.5 2.5"/></symbol>
<symbol id="i-repeat" viewBox="0 0 24 24"><path d="M17 2.8 20.5 6 17 9.2M20.5 6H8a4.5 4.5 0 0 0-4.5 4.5v.5M7 21.2 3.5 18 7 14.8M3.5 18H16a4.5 4.5 0 0 0 4.5-4.5V13"/></symbol>
<symbol id="i-refresh" viewBox="0 0 24 24"><path d="M20.5 12a8.5 8.5 0 1 1-2.5-6M20.8 3.5v4h-4"/></symbol>
<symbol id="i-check" viewBox="0 0 24 24"><path d="m4.5 12.5 5 5 10-11"/></symbol>
<symbol id="i-wifi" viewBox="0 0 24 24"><path d="M2.5 9a15 15 0 0 1 19 0M5.5 12.5a10.5 10.5 0 0 1 13 0M8.6 16a6 6 0 0 1 6.8 0M12 19.4v.2"/></symbol>
</svg>
<header class="topbar">
 <div class="brand">
  <img class="logo" src="/icon.jpg" alt="Cyberman" style="border-radius:12px;object-fit:cover">
  <h1><span class="l1">CYBERMAN</span><br><span class="l2">COMMAND CENTER</span></h1>
  <span class="verbadge" id="ccVerHeader" title="Command Center version">v__CC_VERSION__</span>
 </div>
 <div class="tagline">Phone · Watch · Lights · Cameras · Mac — One Place</div>
 <div class="topright">
  <span class="syspill off" id="sysPill"><span class="dot"></span><span id="sysPillTxt">CHECKING…</span></span>
  <span class="clock" id="clock"></span>
  <button class="iconbtn" title="Settings" onclick="goCard('card-settings')"><svg class="ic"><use href="#i-gear"/></svg></button>
  <button class="iconbtn" title="About: Command Center v__CC_VERSION__ — localhost only, never port-forward" onclick="alert('Cyberman Command Center v__CC_VERSION__\nUI localhost only (127.0.0.1:8771); Mac-camera LAN endpoint on 8772 needs your Mac token. Never port-forward any of it, the phone API (8770), or CybermanServer (8000).')"><svg class="ic"><use href="#i-info"/></svg></button>
 </div>
</header>
<div class="layout">
<aside class="sidebar">
 <nav class="nav" id="sideNav">
  <a href="#dashboard" data-nav="dashboard" class="active"><svg class="ic"><use href="#i-home"/></svg>Dashboard</a>
  <a href="#card-phone" data-nav="card-phone"><svg class="ic"><use href="#i-phone"/></svg>Phone</a>
  <a href="#card-cameras" data-nav="card-cameras"><svg class="ic"><use href="#i-camera"/></svg>Cameras</a>
  <a href="#card-lights" data-nav="card-lights"><svg class="ic"><use href="#i-bulb"/></svg>Lights</a>
  <a href="#card-music" data-nav="card-music"><svg class="ic"><use href="#i-music"/></svg>Music</a>
  <a href="#card-texts" data-nav="card-texts"><svg class="ic"><use href="#i-chat"/></svg>Texts</a>
  <a href="#card-clipboard" data-nav="card-clipboard"><svg class="ic"><use href="#i-clip"/></svg>Clipboard</a>
  <a href="#card-spark" data-nav="card-spark"><svg class="ic"><use href="#i-bolt"/></svg>Spark</a>
  <a href="#card-mac" data-nav="card-mac"><svg class="ic"><use href="#i-laptop"/></svg>Mac Agent</a>
  <a href="#card-server" data-nav="card-server"><svg class="ic"><use href="#i-server"/></svg>Server</a>
  <div class="sep"></div>
  <a href="#card-settings" data-nav="card-settings"><svg class="ic"><use href="#i-gear"/></svg>Settings</a>
 </nav>
 <div class="scenic" aria-hidden="true"><div class="moon"></div>
  <svg viewBox="0 0 212 130" preserveAspectRatio="none"><path d="M0 130 40 62 78 96 118 44 160 88 212 52v78z" fill="#0a2236"/><path d="M0 130 26 92l14 20 12-26 18 34 16-22 20 32zM120 130l18-30 14 18 16-28 18 30 14-16 12 26z" fill="#04101c"/></svg>
 </div>
 <div style="text-align:center;padding:10px 0 2px"><img src="/icon.jpg" alt="Cyberman" style="width:84px;height:84px;border-radius:18px;object-fit:cover;filter:drop-shadow(0 0 12px rgba(44,232,213,.5))"></div>
 <div class="services">
  <div class="ver">Command Center <span id="ccVer">v__CC_VERSION__</span></div>
  <div class="svc"><span class="dot" id="svcDotAll"></span>Connected Services</div>
  <div class="svc">Phone<span class="st" id="svcPhone">—</span></div>
  <div class="svc">Lights<span class="st" id="svcLights">—</span></div>
  <div class="svc">Cameras<span class="st" id="svcCameras">—</span></div>
  <div class="svc">Mac Agent<span class="st" id="svcMac">—</span></div>
  <div class="svc">Server<span class="st" id="svcServer">—</span></div>
 </div>
</aside>
<main id="dashboard">
 <div class="strip">
  <div class="scard"><svg class="ic"><use href="#i-phone"/></svg><div><div class="t">Phone</div><div class="s off" id="stripPhone"><span class="dot"></span>Checking…</div></div><div class="right" id="stripPhoneBatt"></div></div>
  <div class="scard"><svg class="ic"><use href="#i-watch"/></svg><div><div class="t">Watch</div><div class="s off" id="stripWatch"><span class="dot"></span>Checking…</div></div><div class="right">Mercury</div></div>
  <div class="scard"><svg class="ic"><use href="#i-bulb"/></svg><div><div class="t">Lights</div><div class="s off" id="stripLights"><span class="dot"></span>Checking…</div></div><div class="right" id="stripLightsPct"></div></div>
  <div class="scard"><svg class="ic"><use href="#i-laptop"/></svg><div><div class="t">Mac Agent</div><div class="s off" id="stripMac"><span class="dot"></span>Checking…</div></div><div class="right" id="stripMacHost"></div></div>
  <div class="scard"><svg class="ic"><use href="#i-server"/></svg><div><div class="t">Server</div><div class="s off" id="stripServer"><span class="dot"></span>Checking…</div></div><div class="right" id="stripServerBatt"></div></div>
 </div>
<div class="grid3">
 <div class="card" id="card-phone"><h2><svg class="ic"><use href="#i-phone"/></svg>PHONE<span class="sp"></span><span id="phonePill"></span></h2>
  <div class="phonerow"><div class="phoneart" aria-hidden="true"></div><div class="kv" id="phoneKv"><b>Status</b><span class="muted">Checking…</span></div></div>
  <div class="btnrow" style="margin-top:12px">
   <button onclick="act('/api/ring')"><svg class="ic"><use href="#i-ring"/></svg>Ring</button>
   <button onclick="phonePhoto(false)"><svg class="ic"><use href="#i-camera"/></svg>Rear photo</button>
   <button onclick="phonePhoto(true)"><svg class="ic"><use href="#i-camera"/></svg>Front photo</button>
   <button onclick="act('/api/battery')"><svg class="ic"><use href="#i-battery"/></svg>Battery</button>
  </div>
  <div id="photoOut"></div>
  <div id="phoneDetails"></div></div>
 <div class="card cam" id="card-cameras"><h2><svg class="ic"><use href="#i-camera"/></svg>PHONE SECURITY CAMERA<span class="sp"></span><span class="hstat" id="phonecamHstat"><span class="dot"></span>Checking…</span></h2>
  <div class="preview" id="phonecamPreview"><div class="ph" id="phonecamPh"><svg class="ic"><use href="#i-camera"/></svg>Live view off — press Live rear or Live front</div><span class="livebadge"><span class="dot"></span>LIVE</span><span class="stamp" id="phonecamStamp"></span></div>
  <div class="camstatusrow"><div id="phonecam" class="camstatus muted">Checking…</div><button type="button" class="camdetailsbtn" id="phonecamDetailsBtn" aria-expanded="false" aria-controls="phonecamDetails" onclick="toggleCamDetails('phone')">Details</button></div>
  <div id="phonecamDetails" class="camdetails" hidden></div>
  <div class="btnrow">
   <button type="button" class="danger" onclick="phoneCamArm(false)"><svg class="ic"><use href="#i-power"/></svg>Arm rear</button>
   <button type="button" class="danger" onclick="phoneCamArm(true)"><svg class="ic"><use href="#i-power"/></svg>Arm front</button>
   <button type="button" onclick="phoneCamDisarm()">Disarm</button>
  </div>
  <div class="btnrow">
   <button type="button" onclick="phoneLiveStart(false)"><svg class="ic fill"><use href="#i-play"/></svg>Live rear</button>
   <button type="button" onclick="phoneLiveStart(true)"><svg class="ic fill"><use href="#i-play"/></svg>Live front</button>
   <button type="button" onclick="phoneLiveStop()"><svg class="ic fill"><use href="#i-stop"/></svg>Stop live</button>
  </div>
  <div class="segrow" role="group" aria-label="Phone camera sensitivity"><span class="seglabel">Sensitivity</span><button type="button" class="segbtn" id="phoneSens-low" aria-pressed="false" onclick="phoneCamSensitivity('low')">Low</button><button type="button" class="segbtn" id="phoneSens-medium" aria-pressed="false" onclick="phoneCamSensitivity('medium')">Medium</button><button type="button" class="segbtn" id="phoneSens-high" aria-pressed="false" onclick="phoneCamSensitivity('high')">High</button></div>
  <div class="segrow" role="group" aria-label="Phone camera capture mode"><span class="seglabel">Capture</span><button type="button" class="segbtn" id="phoneCap-photo" aria-pressed="false" onclick="phoneCamCaptureMode('photo')">Photo</button><button type="button" class="segbtn" id="phoneCap-photo_video" aria-pressed="false" onclick="phoneCamCaptureMode('photo_video')">Photo+Video</button><button type="button" class="segbtn" id="phoneCap-video" aria-pressed="false" title="Video only: watch still gets a thumbnail buzz; no photo is saved." onclick="phoneCamCaptureMode('video')">Video</button></div>
  <div id="phonecamOut"></div>
  <div class="recentalerts" id="phoneRecentAlerts"><div class="rahead"><button type="button" class="raheadbtn" onclick="openAlertHistory('phone')">Recent alerts</button><button type="button" class="raviewall" onclick="openAlertHistory('phone')">View all</button></div><div class="rastrip" id="phoneAlertStrip"><span class="muted">Loading…</span></div></div></div>
 <div class="card cam" id="card-maccamera"><h2><svg class="ic"><use href="#i-camera"/></svg>MAC CAMERA<span class="sp"></span><span class="hstat" id="maccamHstat"><span class="dot"></span>Checking…</span></h2>
  <div class="preview" id="maccamPreview"><div class="ph" id="maccamPh"><svg class="ic"><use href="#i-camera"/></svg>Live view off — press Live view</div><span class="livebadge"><span class="dot"></span>LIVE</span><span class="stamp" id="maccamStamp"></span></div>
  <div class="camstatusrow"><div id="maccam" class="camstatus muted">Checking…</div><button type="button" class="camdetailsbtn" id="maccamDetailsBtn" aria-expanded="false" aria-controls="maccamDetails" onclick="toggleCamDetails('mac')">Details</button></div>
  <div id="maccamDetails" class="camdetails" hidden></div>
  <div class="btnrow">
   <button type="button" class="danger" onclick="macCamArm(true)"><svg class="ic"><use href="#i-camera"/></svg>Arm Mac camera</button>
   <button type="button" onclick="macCamArm(false)">Disarm</button>
  </div>
  <div class="btnrow">
   <button type="button" onclick="macPreview(true)"><svg class="ic fill"><use href="#i-play"/></svg>Live view</button>
   <button type="button" onclick="macPreview(false)"><svg class="ic fill"><use href="#i-stop"/></svg>Stop live</button>
  </div>
  <div class="segrow" role="group" aria-label="Mac camera sensitivity"><span class="seglabel">Sensitivity</span><button type="button" class="segbtn" id="macSens-low" aria-pressed="false" onclick="macCamSensitivity('low')">Low</button><button type="button" class="segbtn" id="macSens-medium" aria-pressed="false" onclick="macCamSensitivity('medium')">Medium</button><button type="button" class="segbtn" id="macSens-high" aria-pressed="false" onclick="macCamSensitivity('high')">High</button></div>
  <div class="segrow" role="group" aria-label="Mac camera capture mode"><span class="seglabel">Capture</span><button type="button" class="segbtn" id="macCap-photo" aria-pressed="false" onclick="macCamCaptureMode('photo')">Photo</button><button type="button" class="segbtn" id="macCap-photo_video" aria-pressed="false" onclick="macCamCaptureMode('photo_video')">Photo+Video</button><button type="button" class="segbtn" id="macCap-video" aria-pressed="false" title="Video only: watch still gets a thumbnail buzz; no photo is saved." onclick="macCamCaptureMode('video')">Video</button></div>
  <button type="button" class="wide" onclick="macSnapshot()"><svg class="ic"><use href="#i-save"/></svg>Save snapshot (.jpg)</button>
  <div id="maccamOut"></div>
  <div class="recentalerts" id="macRecentAlerts"><div class="rahead"><button type="button" class="raheadbtn" onclick="openAlertHistory('mac')">Recent alerts</button><button type="button" class="raviewall" onclick="openAlertHistory('mac')">View all</button></div><div class="rastrip" id="macAlertStrip"><span class="muted">Loading…</span></div></div></div>
 <div class="card" id="card-music"><h2><svg class="ic"><use href="#i-music"/></svg>MUSIC</h2>
  <div class="musiccols"><div class="musicmain">
  <div class="player">
   <div class="art" id="npArt"><svg width="52" height="52" viewBox="0 0 24 24" fill="none" stroke="#2ce8d5" stroke-width="1.4"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.6" fill="#2ce8d5" stroke="none"/><path d="M12 3a9 9 0 0 1 7.8 4.5M12 21a9 9 0 0 1-7.8-4.5" stroke-linecap="round"/></svg></div>
   <div class="track">
    <div class="artist" id="npArtist">—</div>
    <div class="title" id="npTitle">Nothing playing</div>
    <div class="album" id="npAlbum"></div>
   </div>
  </div>
  <div class="progress"><div id="npBar"></div></div>
  <div class="times"><span id="npPos">0:00</span><span id="npDur"></span></div>
  <div class="transport">
   <button class="mini" disabled title="Shuffle isn't wired to Pandora — no real action behind it"><svg class="ic"><use href="#i-shuffle"/></svg></button>
   <button class="round" title="Replay" aria-label="Replay" onclick="music('replay')"><svg viewBox="0 0 24 24"><path d="M12 5V1.8L6.8 6 12 10.2V7c3.3 0 6 2.7 6 6s-2.7 6-6 6-6-2.7-6-6H4c0 4.4 3.6 8 8 8s8-3.6 8-8-3.6-8-8-8z"/></svg></button>
   <button class="round big" id="npPlayBtn" title="Play/Pause" aria-label="Play or pause" onclick="music('playpause')"><svg viewBox="0 0 24 24" id="npPlayIcon"><path d="M8 5v14l11-7z"/></svg></button>
   <button class="round" title="Skip / next" aria-label="Skip to next" onclick="music('next')"><svg viewBox="0 0 24 24"><path d="M6 6l8.5 6L6 18zM16 6h2.5v12H16z"/></svg></button>
   <button class="mini" disabled title="Repeat isn't wired to Pandora — Replay restarts the song"><svg class="ic"><use href="#i-repeat"/></svg></button>
  </div>
  <div class="volrow">
   <svg class="ic"><use href="#i-vol"/></svg>
   <input type="range" id="npVol" min="0" max="100" value="50" oninput="$('npVolPct').textContent=this.value+'%'" onchange="setVolume(this.value)" title="Volume">
   <span class="pct" id="npVolPct">—</span>
  </div>
  <div class="artistrow">
   <input id="artist" placeholder="Play artist… e.g. Bob Dylan">
   <button onclick="playArtist()">Play artist</button>
  </div>
  <div class="videorow" id="videoRow">
   <div class="videohead"><span class="vtitle">WEBSITE VIDEO</span><span id="videoStatus" class="muted">Checking…</span></div>
   <div class="videobtns">
    <span class="vlabel">Phone</span>
    <button type="button" title="Phone video play/pause" aria-label="Phone video play or pause" onclick="phoneVideo('toggle')">▶/❚❚</button>
    <button type="button" title="Phone video volume down" onclick="phoneVideo('volumeDown')">Vol−</button>
    <button type="button" title="Phone video volume up" onclick="phoneVideo('volumeUp')">Vol+</button>
    <span class="vlabel">Mac</span>
    <button type="button" title="Mac browser video play/pause" aria-label="Mac video play or pause" onclick="macVideo('toggle')">▶/❚❚</button>
    <button type="button" title="Mac volume down" onclick="macVideo('volumeDown')">Vol−</button>
    <button type="button" title="Mac volume up" onclick="macVideo('volumeUp')">Vol+</button>
   </div>
  </div>
  </div>
  <div class="lyrics"><h3>LYRICS</h3><div class="lyricbox" id="lyricBox"><span class="muted">Lyrics appear here when a song plays (via LRCLIB; only title/artist/album/duration are sent).</span></div></div>
  </div>
 </div>
 <div class="card" id="card-lights"><h2><svg class="ic"><use href="#i-bulb"/></svg>LIGHTS<span class="sp"></span><span id="lightsPill"></span></h2>
  <div class="lightrow">
   <div class="bulb off" id="bulbVisual"><div class="glass"></div><div class="base"></div></div>
   <div class="lightmeta">
    <div class="name" id="lightName">AiDot bulb</div>
    <div class="state" id="lightState">Checking…</div>
    <div class="brightrow"><svg class="ic"><use href="#i-bulb"/></svg><input type="range" id="bright" min="1" max="100" value="100" oninput="$('brightPct').textContent=this.value+'%'" onchange="lightsPercent(this.value)" title="Brightness"><svg class="ic"><use href="#i-sun"/></svg><span id="brightPct">—</span></div>
   </div>
  </div>
  <div id="lights"></div>
  <div class="scene-grid">
   <button onclick="lights('on')"><svg class="ic"><use href="#i-power"/></svg>On</button>
   <button onclick="lights('off')"><svg class="ic"><use href="#i-power"/></svg>Off</button>
   <button onclick="lights('movie')"><svg class="ic"><use href="#i-film"/></svg>Movie</button>
   <button onclick="lights('night')"><svg class="ic"><use href="#i-moon"/></svg>Night</button>
   <button onclick="lights('focus')"><svg class="ic"><use href="#i-target"/></svg>Focus</button>
   <button onclick="lights('sunrise')"><svg class="ic"><use href="#i-sunrise"/></svg>Sunrise</button>
   <button onclick="lights('party')"><svg class="ic"><use href="#i-party"/></svg>Party</button>
   <button onclick="lights('warm')"><svg class="ic"><use href="#i-sun"/></svg>Warm</button>
  </div></div>
 <div class="card" id="card-texts"><h2><svg class="ic"><use href="#i-chat"/></svg>TEXTS</h2><div id="texts" class="muted">Read latest texts from the phone.</div>
  <button onclick="readTexts()">Read texts</button>
  <div id="replyBar" class="replybar"><span id="replyBarText"></span><button type="button" onclick="clearReply()">Clear</button></div>
  <input id="textTo" placeholder="Name or number" oninput="replyToEdited()"><input id="textMsg" placeholder="Message">
  <button onclick="sendText()">Send text…</button></div>
 <div class="card" id="card-clipboard"><h2><svg class="ic"><use href="#i-clip"/></svg>CLIPBOARD</h2><div id="macclip" class="muted">Mac clipboard not fetched yet.</div>
  <button onclick="fetchMacClip()">Fetch Mac clipboard</button>
  <input id="clipText" placeholder="Text to put on Mac / send to phone">
  <button onclick="setMacClip()">Set Mac clipboard</button>
  <button onclick="sendPhoneClip()">Send to phone</button>
  <button onclick="fetchPhoneClips()">Fetch phone clips</button>
  <div id="clips"></div></div>
 <div class="card" id="card-spark"><h2><svg class="ic"><use href="#i-bolt"/></svg>SPARK</h2><div class="muted">Ask Spark (via phone relay; reply can take a minute)</div>
  <input id="sparkMsg" placeholder="Message for Spark…">
  <button onclick="askSpark()">Ask Spark</button><pre id="sparkOut"></pre></div>
 <div class="card" id="card-mac"><h2><svg class="ic"><use href="#i-laptop"/></svg>MAC AGENT</h2>
  <div id="mac" class="muted">Checking…</div>
  <div class="phonerow" style="margin-top:10px;align-items:center">
   <div class="laptop" aria-hidden="true"><div class="screen"><svg viewBox="0 0 24 24"><path d="M17.05 12.54c-.03-2.89 2.36-4.27 2.47-4.34-1.35-1.97-3.44-2.24-4.18-2.27-1.78-.18-3.47 1.05-4.37 1.05-.9 0-2.29-1.02-3.77-1-1.94.03-3.72 1.13-4.72 2.86-2.01 3.49-.51 8.66 1.45 11.5.96 1.39 2.1 2.94 3.6 2.88 1.45-.06 2-.93 3.74-.93s2.24.93 3.76.9c1.55-.02 2.54-1.41 3.49-2.8 1.1-1.61 1.55-3.17 1.58-3.25-.04-.02-3.03-1.16-3.05-4.6ZM14.15 4.06c.8-.97 1.34-2.31 1.19-3.65-1.15.05-2.55.77-3.38 1.74-.74.86-1.39 2.23-1.22 3.55 1.29.1 2.6-.65 3.41-1.64Z"/></svg></div><div class="deck"></div></div>
   <div>
    <div id="macName" style="font-weight:650;margin-bottom:8px">CybermanMac agent</div>
    <button onclick="reconnectMac()"><svg class="ic"><use href="#i-refresh"/></svg>Reconnect</button>
    <button disabled title="Command Center can't launch the agent — it runs as a LaunchAgent on the Mac"><svg class="ic fill"><use href="#i-play"/></svg>Start</button>
   </div>
  </div></div>
 <div class="card" id="card-settings"><h2><svg class="ic"><use href="#i-gear"/></svg>SETTINGS</h2>
  <label class="fl">Phone IP (Moto G on home Wi-Fi)</label>
  <input id="phoneHost" placeholder="192.168.254.xx">
  <label class="fl">Phone API token</label>
  <input id="phoneToken" type="password" autocomplete="off" placeholder="Phone API token (from CybermanWatch Command Center card)">
  <label class="fl">Phone TLS fingerprint (SHA-256, blank keeps saved)</label>
  <input id="phoneTlsFingerprint" autocomplete="off" spellcheck="false" placeholder="64 hex characters (colons ok)">
  <label class="fl">Mac agent host (this Mac's Wi-Fi IP; agent does not listen on 127.0.0.1)</label>
  <input id="macHost" placeholder="192.168.254.79">
  <label class="fl">CybermanMac agent token</label>
  <input id="macToken" type="password" autocomplete="off" placeholder="CybermanMac agent token">
  <label class="fl">Mac TLS fingerprint (SHA-256, blank keeps saved)</label>
  <input id="macTlsFingerprint" autocomplete="off" spellcheck="false" placeholder="64 hex characters (colons ok)">
  <label class="fl">CybermanServer IP (iPhone, snapshot saves)</label>
  <input id="serverHost" placeholder="192.168.254.82">
  <label class="fl">CybermanServer token (v5 pairing)</label>
  <input id="serverToken" type="password" autocomplete="off" placeholder="CybermanServer token (from the server update output)">
  <label class="fl">CybermanServer TLS fingerprint (SHA-256, blank keeps saved)</label>
  <input id="serverTlsFingerprint" autocomplete="off" spellcheck="false" placeholder="64 hex characters (colons ok)">
  <label class="fl">Mac camera device index (0 = FaceTime usually)</label>
  <input id="macCameraDevice" placeholder="0">
  <button class="wide" onclick="saveSettings()"><svg class="ic"><use href="#i-save"/></svg>Save settings</button>
  <button class="wide" onclick="testServer()">Test CybermanServer</button>
  <div id="setMsg" class="muted"></div>
  <div id="tlsWarn" class="note"></div>
  <div class="note">Tokens are stored only on this Mac (0600) and never shown back; blank token fields keep the saved ones.</div></div>
 <div class="card" id="card-activity"><h2><svg class="ic"><use href="#i-activity"/></svg>LIVE ACTIVITY</h2>
  <ul class="activity" id="activity"></ul>
  <button class="wide" onclick="toggleLog()">View Full Log</button>
  <div id="logWrap" style="display:none"><pre id="log"></pre></div></div>
 <div class="card" id="card-system"><h2><svg class="ic"><use href="#i-server"/></svg>SYSTEM STATUS</h2>
  <div class="gauges">
   <div class="gauge"><div class="ring"><svg viewBox="0 0 84 84"><circle class="trackc" cx="42" cy="42" r="35"/><circle class="valc" id="gCpu" cx="42" cy="42" r="35" stroke-dasharray="220" stroke-dashoffset="220"/></svg><div class="ctr"><div class="lab">CPU</div><div class="num" id="gCpuNum">—</div></div></div></div>
   <div class="gauge"><div class="ring"><svg viewBox="0 0 84 84"><circle class="trackc" cx="42" cy="42" r="35"/><circle class="valc" id="gRam" cx="42" cy="42" r="35" stroke-dasharray="220" stroke-dashoffset="220"/></svg><div class="ctr"><div class="lab">RAM</div><div class="num" id="gRamNum">—</div></div></div></div>
   <div class="gauge"><div class="ring"><svg viewBox="0 0 84 84"><circle class="trackc" cx="42" cy="42" r="35"/><circle class="valc" id="gDisk" cx="42" cy="42" r="35" stroke-dasharray="220" stroke-dashoffset="220"/></svg><div class="ctr"><div class="lab">Disk</div><div class="num" id="gDiskNum">—</div></div></div></div>
   <div class="gauge"><div class="ring"><svg viewBox="0 0 84 84"><circle class="trackc" cx="42" cy="42" r="35"/><circle class="valc" id="gWifi" cx="42" cy="42" r="35" stroke-dasharray="220" stroke-dashoffset="220"/></svg><div class="ctr"><div class="lab">Wi-Fi</div><div class="num" id="gWifiNum">—</div></div></div><div class="sub" id="gWifiSsid" title="">—</div></div>
  </div>
  <div class="kv" id="systemKv"><b>Status</b><span class="muted">Checking…</span></div></div>
</div>
<div class="serverrow">
 <div class="card" id="card-server"><h2><svg class="ic"><use href="#i-server"/></svg>CYBERMANSERVER<span class="sp"></span><span id="serverPill"></span></h2>
  <div class="kv" id="serverKv"><b>Status</b><span class="muted">Checking…</span></div>
  <div class="btnrow" style="margin-top:12px">
   <a class="save" id="serverDashLink" href="#" target="_blank" rel="noopener">Open dashboard</a>
   <a class="save" id="serverLightsLink" href="#" target="_blank" rel="noopener">Open lights</a>
   <button onclick="refreshServer()">Refresh</button>
  </div>
  <div class="note">CybermanServer lives on the iPhone 7 — always-on even when this Mac sleeps. This card just controls it from here.</div></div>
 <div class="card" id="card-serverfiles"><h2><svg class="ic"><use href="#i-clip"/></svg>SERVER FILES<span class="sp"></span><button onclick="loadServerFiles()">Refresh</button></h2>
  <div id="serverFiles" class="muted">Loading…</div>
  <div class="uploadrow">
   <label class="chooselabel" for="serverUploadFile">Choose file<span class="chosen" id="serverUploadName">No file chosen</span><input type="file" id="serverUploadFile" onchange="$('serverUploadName').textContent=this.files.length?this.files[0].name:'No file chosen'"></label>
   <button onclick="uploadServerFile()">Upload</button>
  </div>
  <div id="serverUploadMsg" class="muted"></div>
  <div class="note">Snapshots and uploads hosted on CybermanServer (100 MB max per file).</div></div>
</div>
</main>
</div>
<div class="ahist" id="alertHistory" onclick="if(event.target===this)closeAlertHistory()"><div class="ahistinner">
  <div class="ahisthead"><h2 id="alertHistoryTitle">Camera alerts</h2><span class="sp"></span><button onclick="loadCameraAlerts()">Refresh</button><button onclick="closeAlertHistory()">Close</button></div>
  <div id="alertHistoryBody" class="muted">Loading…</div>
  <div class="alertpager" id="alertPager" style="display:none"><button id="alertPrev" onclick="alertHistoryPageGo(-1)">← Newer</button><span class="muted" id="alertPageInfo"></span><button id="alertNext" onclick="alertHistoryPageGo(1)">Older →</button></div>
 </div></div>
<div class="lightbox" id="alertLightbox" onclick="if(event.target===this)closeCameraAlert()"><div class="lbinner">
  <img id="alertLightboxImg" alt="Camera alert snapshot">
  <video id="alertLightboxVideo" controls autoplay muted playsinline preload="metadata" style="display:none"></video>
  <div class="lbcap" id="alertLightboxCap"></div>
  <div class="lbnav"><button id="alertLbPrev" onclick="cameraAlertNav(-1)">← Previous</button><span class="lbcount" id="alertLbCount"></span><button id="alertLbNext" onclick="cameraAlertNav(1)">Next →</button></div>
  <a class="save" id="alertLightboxDownload" href="#">Download</a>
  <button id="alertLightboxDelete" onclick="deleteLightboxAlert()">Delete</button>
  <button onclick="closeCameraAlert()">Close</button>
 </div></div>
<script>
const $=id=>document.getElementById(id);
const esc=s=>String(s==null?'':s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/\"/g,'&quot;').replace(/'/g,'&#39;');
function log(m){$('log').textContent=(typeof m==='string'?m:JSON.stringify(m,null,1))+'\n'+$('log').textContent}
function toggleLog(){const w=$('logWrap');w.style.display=w.style.display==='none'?'block':'none'}
async function j(u,o){const r=await fetch(u,o);return r.json()}
function details(data){return '<details><summary>Details</summary><pre>'+esc(JSON.stringify(data,null,1))+'</pre></details>'}
function prettyMacBattery(raw){const pct=raw.match(/(\d+)%/);if(!pct)return raw;let out=pct[1]+'%';if(/charging/i.test(raw)&&!/discharging/i.test(raw))out+=' · charging';else if(/discharging/i.test(raw))out+=' · on battery';else if(/charged/i.test(raw))out+=' · charged';const rem=raw.match(/(\d+:\d+) remaining/);if(rem&&rem[1]!=='0:00')out+=' · '+rem[1]+' left';return out}
function safePercent(v){if(v==null||v==='')return null;const n=Number(v);return Number.isFinite(n)&&n>=0&&n<=100?Math.round(n):null}
function safeImageBase64(v){return typeof v==='string'&&v.length<=8*1024*1024&&/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(v)?v:''}
function safeArtworkURL(v){try{const u=new URL(v);return u.protocol==='https:'?u.href:''}catch(_){return ''}}
function kv(rows){return rows.filter(r=>r[1]!==''&&r[1]!=null).map(r=>'<b>'+esc(r[0])+'</b><span>'+(r[2]?r[1]:esc(r[1]))+'</span>').join('')}
function goCard(id){const el=$(id);if(el)el.scrollIntoView({behavior:'smooth',block:'start'})}
/* clock */
function tickClock(){const d=new Date();const days=['Sun','Mon','Tue','Wed','Thu','Fri','Sat'];const mon=['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];let h=d.getHours();const ap=h>=12?'PM':'AM';h=h%12||12;$('clock').textContent=days[d.getDay()]+', '+mon[d.getMonth()]+' '+d.getDate()+', '+d.getFullYear()+'  '+h+':'+String(d.getMinutes()).padStart(2,'0')+' '+ap}
tickClock();setInterval(tickClock,1000);
/* live activity: real events this session only */
const ACT_ICONS={phone:'i-phone',lights:'i-bulb',music:'i-music',text:'i-chat',camera:'i-camera',mac:'i-laptop',spark:'i-bolt',clip:'i-clip',sys:'i-activity',settings:'i-gear'};
function addActivity(kind,text){
 const li=document.createElement('li');
 const t=new Date();let h=t.getHours();const ap=h>=12?'PM':'AM';h=h%12||12;
 li.innerHTML='<svg class="ic"><use href="#'+(ACT_ICONS[kind]||'i-activity')+'"/></svg><span class="when">'+h+':'+String(t.getMinutes()).padStart(2,'0')+' '+ap+'</span><span>'+esc(text)+'</span>';
 const list=$('activity');list.insertBefore(li,list.firstChild);
 while(list.children.length>30)list.removeChild(list.lastChild);
}
addActivity('sys','Command Center opened');
/* nav active highlight */
const navLinks=document.querySelectorAll('#sideNav a');
function setActive(id){navLinks.forEach(a=>a.classList.toggle('active',a.getAttribute('data-nav')===id))}
navLinks.forEach(a=>a.addEventListener('click',()=>setActive(a.getAttribute('data-nav'))));
if(window.IntersectionObserver){
 const seen=new Map();
 const obs=new IntersectionObserver(es=>{es.forEach(e=>{seen.set(e.target.id,e.isIntersecting)});for(const a of navLinks){const id=a.getAttribute('data-nav');if(id!=='dashboard'&&seen.get(id)){setActive(id);return}}setActive('dashboard')},{rootMargin:'-90px 0px -55% 0px'});
 ['card-phone','card-cameras','card-lights','card-music','card-texts','card-clipboard','card-spark','card-mac','card-settings'].forEach(id=>{const el=$(id);if(el)obs.observe(el)});
}
let lastStatus=null,prevState={};
function strip(id,cls,text){const el=$(id);el.className='s '+cls;el.innerHTML='<span class="dot"></span>'+esc(text)}
function svc(id,ok,warn){const el=$(id);el.innerHTML=ok?'<span class="good">✓</span>':(warn?'<span class="warn">●</span>':'<span class="bad">✗</span>')}
function gauge(id,numId,pct){
 const c=$(id),n=$(numId);
 if(pct==null||pct<0){c.style.strokeDashoffset=220;n.textContent='—';return}
 const v=Math.max(0,Math.min(100,pct));
 c.style.strokeDashoffset=220*(1-v/100);
 n.textContent=Math.round(v)+'%';
}
function fmtUptime(sec){if(sec==null||sec<0)return '—';const d=Math.floor(sec/86400),h=Math.floor(sec%86400/3600),m=Math.floor(sec%3600/60);if(d>0)return d+'d '+h+'h';if(h>0)return h+'h '+m+'m';return m+'m'}
function transition(key,val,kind,onText,offText){
 if(prevState[key]!==undefined&&prevState[key]!==val)addActivity(kind,val?onText:offText);
 prevState[key]=val;
}
/* Refresh guard: periodic polls never pile up behind a slow
   status response, and a queued/explicit refresh re-runs once
   after. Sequence numbers ensure an older response can never
   overwrite state from a newer request. */
let refreshInFlight=false,refreshQueued=false,refreshSeq=0;
async function refresh(){
 if(refreshInFlight){refreshQueued=true;return}
 refreshInFlight=true;
 const seq=++refreshSeq;
 try{
 let s;
 try{s=await j('/api/ui/status')}catch(e){return}
 if(seq!==refreshSeq)return; /* stale response: newer refresh owns the UI */
 lastStatus=s;
 const phoneD=s.phone.connected?(s.phone.data||{}):null;
 const batt=phoneD&&phoneD.battery?phoneD.battery:{};
 const pc=phoneD?phoneD.camera:null;
 const mc=s.macCamera||{};
 const lightsD=s.lights.connected?(s.lights.data||{}):null;
 /* aggregate pill + strip + services */
 const onlineCount=[s.phone.connected,s.lights.connected,s.mac.connected,!!(s.server&&s.server.connected)].filter(Boolean).length;
 const pill=$('sysPill');
 if(s.phone.connected&&onlineCount>=2){pill.className='syspill';$('sysPillTxt').textContent='SYSTEM ONLINE'}
 else if(onlineCount>=1){pill.className='syspill partial';$('sysPillTxt').textContent='PARTIALLY ONLINE'}
 else{pill.className='syspill off';$('sysPillTxt').textContent='SYSTEM OFFLINE'}
 $('svcDotAll').className='dot '+(onlineCount===4?'on':onlineCount>0?'warn':'');
 strip('stripPhone',s.phone.connected?'on':'off',s.phone.connected?'Connected':'Not Connected');
 $('stripPhoneBatt').innerHTML=safePercent(batt.percent)!=null?('<span class="batt"><i style="width:'+Math.max(4,safePercent(batt.percent)*0.26)+'px"></i></span> '+safePercent(batt.percent)+'%'):'';
 const bridge=!!(phoneD&&phoneD.bridgeRunning),notif=!!(phoneD&&phoneD.notificationAccess);
 if(s.phone.connected&&bridge)strip('stripWatch','on','Bridge running');
 else if(s.phone.connected)strip('stripWatch','warn','Bridge stopped');
 else strip('stripWatch','off','Unknown');
 strip('stripLights',s.lights.connected?'on':'off',s.lights.connected?'Connected':'Not Connected');
 $('stripLightsPct').innerHTML=lightsD&&safePercent(lightsD.percent)!=null?(safePercent(lightsD.percent)+'% <svg class="ic" style="width:16px;height:16px"><use href="#i-sun"/></svg>'):'';
 strip('stripMac',s.mac.connected?'on':'off',s.mac.connected?'Connected':'Not Connected');
 $('stripMacHost').textContent=s.mac.connected&&s.mac.data?(s.mac.data.host||''):'';
 svc('svcPhone',s.phone.connected,false);
 svc('svcLights',s.lights.connected,false);
 svc('svcCameras',!!((pc&&pc.sessionRunning)||mc.running),!!((pc&&pc.armed)||mc.armed));
 svc('svcMac',s.mac.connected,false);
 renderServer(s);
 {const ts=s.transportSecurity||{};const legacy=[];if(ts.phone==='http-legacy')legacy.push('Phone API');if(ts.mac==='http-legacy')legacy.push('Mac agent');if(ts.server==='http-legacy')legacy.push('CybermanServer');$('tlsWarn').innerHTML=legacy.length?('<span class="warn">⚠ Legacy HTTP (unencrypted) to: '+esc(legacy.join(', '))+'.</span> Tokens on those links cross your Wi-Fi in cleartext. Add the peer\'s TLS fingerprint above once it serves TLS — a saved fingerprint is mandatory and never downgrades to HTTP.'):''}
 transition('phone',s.phone.connected,'phone','Phone connected'+(s.settings&&s.settings.phoneHost?' ('+s.settings.phoneHost+')':''),'Phone disconnected');
 transition('lights',s.lights.connected,'lights','Lights connected','Lights disconnected');
 transition('mac',s.mac.connected,'mac','Mac Agent connected','Mac Agent disconnected');
 transition('pcArm',!!(pc&&pc.armed),'camera','Phone camera ARMED','Phone camera disarmed');
 transition('mcArm',!!mc.armed,'camera','Mac camera ARMED','Mac camera disarmed');
 /* phone card */
 $('phonePill').innerHTML=s.phone.connected?'<span class="pillok">Connected</span>':'<span class="pilloff">Not connected</span>';
 if(s.phone.connected){
  $('phoneKv').innerHTML=kv([
   ['Battery',batt.percent!=null?batt.percent+'%'+(batt.charging?' (charging)':''):'—'],
   ['CybermanWatch',phoneD.version?('v'+phoneD.version):'—'],
   ['Bridge',bridge?'running':'stopped'],
   ['Notifications',notif?'on':'off'],
   ['Camera permission',phoneD.cameraGranted?'granted':'not granted'],
   ['Phone API',phoneD.api&&phoneD.api.address?phoneD.api.address:'—']]);
  $('phoneDetails').innerHTML=details(phoneD);
 }else{
  $('phoneKv').innerHTML=kv([['Status','<span class="bad">Not connected</span>',true],['Reason',s.phone.reason]]);
  $('phoneDetails').innerHTML='';
 }
 /* lights card */
 $('lightsPill').innerHTML=s.lights.connected?'<span class="pillok">Connected</span>':'<span class="pilloff">Not connected</span>';
 if(s.lights.connected&&lightsD){
  const nameMatch=/•\s*([^:]+):/.exec(lightsD.text||'');
  $('lightName').textContent=nameMatch?nameMatch[1].trim():'AiDot bulb';
  const on=lightsD.on===true,off=lightsD.on===false;
  $('lightState').textContent=(on?'On':off?'Off':'State unknown')+(lightsD.percent!=null?' · '+lightsD.percent+'%':'')+(lightsD.kelvin?' · '+lightsD.kelvin+'K':'')+(lightsD.scene?' · scene: '+lightsD.scene:'');
  $('bulbVisual').className='bulb'+(on?'':' off');
  if(lightsD.percent!=null&&document.activeElement!==$('bright')){$('bright').value=lightsD.percent;$('brightPct').textContent=lightsD.percent+'%'}
  $('lights').innerHTML=(lightsD.timer?'<div class="muted">Timer: '+esc(lightsD.timer)+'</div>':'')+details(lightsD);
 }else{
  $('lightState').textContent='Not connected';
  $('bulbVisual').className='bulb off';
  $('lights').innerHTML='<span class="bad">Not connected</span> — '+esc(s.lights.reason);
 }
 /* mac agent card */
 if(s.mac.connected){const d=s.mac.data||{};
  $('mac').innerHTML='<span class="good">● Connected</span>'+(d.host?' — '+esc(d.host):'');
  $('macName').textContent='CybermanMac'+(d.version?' v'+d.version:' agent');
  $('mac').innerHTML+='<div class="kv">'+kv([
   ['Battery',d.battery?prettyMacBattery(String(d.battery)):''],
   ['Wi-Fi',d.wifi?d.wifi:''],
   ['Disk free',d.diskFreeGB!=null?Math.round(d.diskFreeGB)+' GB':'']])+'</div>'+details(d);
 }else{
  $('mac').innerHTML='<span class="bad">Not connected</span> — '+esc(s.mac.reason);
  $('macName').textContent='CybermanMac agent';
 }
 renderPhoneCam(s);renderMacCam(s.macCamera);
 /* system status */
 const sys=s.system||{};
 gauge('gCpu','gCpuNum',sys.cpuPercent);
 gauge('gRam','gRamNum',sys.ramPercent);
 gauge('gDisk','gDiskNum',sys.diskPercent);
 if(sys.wifi){$('gWifi').style.strokeDashoffset=0;$('gWifiNum').textContent='On';$('gWifiSsid').textContent=sys.wifi;$('gWifiSsid').title=sys.wifi}
 else{$('gWifi').style.strokeDashoffset=220;$('gWifiNum').textContent='—';$('gWifiSsid').textContent='—';$('gWifiSsid').title=''}
 if(sys.version){$('ccVer').textContent='v'+sys.version;$('ccVerHeader').textContent='v'+sys.version}
 $('systemKv').innerHTML=kv([
  ['IP (Phone)',s.settings&&s.settings.phoneHost?s.settings.phoneHost:'—'],
  ['IP (Mac)',sys.macIp?sys.macIp:'—'],
  ['Mac uptime',fmtUptime(sys.uptimeSeconds)],
  ['CybermanWatch',phoneD&&phoneD.version?('v'+phoneD.version):'—'],
  ['Command Center','v'+(sys.version||'__CC_VERSION__')],
  ['CybermanMac',s.mac.connected?('connected'+(s.mac.data&&s.mac.data.version?' v'+s.mac.data.version:'')):'<span class="warn">Not Connected</span>',true]]);
 /* settings prefill (never tokens) */
 if(s.settings){
  if(!$('phoneHost').value)$('phoneHost').value=s.settings.phoneHost||'';
  if(!$('serverHost').value)$('serverHost').value=s.settings.serverHost||'';
  if(!$('macHost').value)$('macHost').value=s.settings.macHost||'';
  if(!$('macCameraDevice').value)$('macCameraDevice').value=s.settings.macCameraDevice;
  $('phoneToken').placeholder=s.settings.phoneTokenSet?'Phone API token (saved — blank keeps it)':'Phone API token (from CybermanWatch Command Center card)';
  $('macToken').placeholder=s.settings.macTokenSet?'CybermanMac agent token (saved — blank keeps it)':'CybermanMac agent token';
  $('serverToken').placeholder=s.settings.serverTokenSet?'CybermanServer token (saved — blank keeps it)':'CybermanServer token (from the server update output)';
  for(const k of['phoneTlsFingerprint','macTlsFingerprint','serverTlsFingerprint']){if(document.activeElement!==$(k)&&!$(k).dataset.dirty)$(k).value=s.settings[k]||''}
 }
 pollMacVideo();
 const c=await j('/api/ui/clips');
 if(seq===refreshSeq&&!refreshQueued)$('clips').innerHTML=c.clips.map((e,i)=>'<div class="clip">'+(i+1)+'. ['+esc(e.source)+'] '+esc(e.text.slice(0,120))+'</div>').join('')||'<div class="muted">No clips yet.</div>';
 }finally{
  refreshInFlight=false;
  if(refreshQueued){refreshQueued=false;refresh()}
 }
}
const ACT_LABELS={'/api/ring':'Ring phone','/api/battery':'Battery check','/api/clipboard':'Clipboard sent to phone','/api/clips':'Fetched phone clips'};
async function act(path,body){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path,body:body||{}})});log(r);if(ACT_LABELS[path])addActivity('phone',ACT_LABELS[path]+(r.ok?'':' (failed)'));refresh();return r}
function lights(a){addActivity('lights','Lights: '+a);act('/api/lights',{action:a})}
function lightsPercent(v){addActivity('lights','Lights: set to '+v+'%');act('/api/lights',{percent:parseInt(v,10)})}
function playArtist(){addActivity('music','Music: Play '+$('artist').value);act('/api/music',{action:'playSearch',query:$('artist').value})}
async function phonePhoto(front){addActivity('camera','Phone '+(front?'front':'rear')+' photo');$('photoOut').innerHTML='<div class="muted">Taking '+(front?'front':'rear')+' photo…</div>';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/photo',body:{format:'json',front:!!front}})});if(r.ok&&r.photoBase64){const src='data:image/jpeg;base64,'+r.photoBase64;const name='cyberman-'+(front?'front':'rear')+'-'+new Date().toISOString().replace(/[:.]/g,'-')+'.jpg';$('photoOut').innerHTML='<img class="frame" alt="Phone photo" src="'+src+'"><div><a class="save" download="'+name+'" href="'+src+'">Save photo (.jpg)</a></div>'}else{$('photoOut').innerHTML='';log(r)}}
let textMessages=[];let replyTarget=null;
function clearReply(){replyTarget=null;$('replyBar').classList.remove('on');$('textTo').value='';$('textTo').placeholder='Name or number';$('textMsg').placeholder='Message'}
function replyToEdited(){if(replyTarget&&$('textTo').value!==replyTarget.label){replyTarget=null;$('replyBar').classList.remove('on');$('textMsg').placeholder='Message'}}
function replyTo(i){const m=textMessages[i];if(!m||!m.replyable||!m.address)return;replyTarget={address:m.address,label:m.from};$('textTo').value=m.from;$('replyBarText').textContent='Replying to '+m.from;$('replyBar').classList.add('on');$('textMsg').placeholder='Reply to '+m.from;$('textMsg').scrollIntoView({behavior:'smooth',block:'center'});$('textMsg').focus()}
async function readTexts(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/texts',body:{limit:5}})});if(r.ok&&r.messages){textMessages=r.messages;$('texts').innerHTML=r.messages.map((m,i)=>'<div class="clip"><b>'+esc(m.from)+'</b> <span class="muted">'+esc(m.at)+'</span><br>'+esc(m.body)+'<br><button type="button" class="replybtn" '+(m.replyable&&m.address?'':'disabled title="'+esc(m.replyDisabledReason||'No sender address to reply to.')+'"')+' onclick="replyTo('+i+')">Reply</button>'+(m.replyable&&m.address?'':'<span class="muted replyreason">'+esc(m.replyDisabledReason||'No sender address to reply to.')+'</span>')+'</div>').join('')||'No texts.';addActivity('text','Read texts ('+r.messages.length+')')}else{log(r)}}
async function fetchPhoneClips(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/clips',body:{}})});log(r);addActivity('clip','Fetched phone clips')}
function sendText(){const label=replyTarget?replyTarget.label:$('textTo').value;const to=replyTarget?replyTarget.address:$('textTo').value;if(!to||!$('textMsg').value){alert('Fill in who it is to and the message.');return}if(confirm('Send text to '+label+'?\n\n'+$('textMsg').value)){addActivity('text','Text sent');act('/api/texts/send',{to:to,message:$('textMsg').value,confirmed:true})}}
async function askSpark(){$('sparkOut').textContent='Asking Spark…';addActivity('spark','Asked Spark');const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark',body:{message:$('sparkMsg').value}})});if(!r.ok||!r.id){$('sparkOut').textContent='Error: '+(r.error||'no reply id');return}for(let i=0;i<24;i++){await new Promise(res=>setTimeout(res,5000));const p=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark/reply',body:{id:r.id}})});if(p.ready){$('sparkOut').textContent='Spark: '+p.text;addActivity('spark','Spark replied');return}$('sparkOut').textContent='Waiting for Spark… ('+((i+1)*5)+'s)'}$('sparkOut').textContent='No reply yet — it may still buzz your watch.'}
async function fetchMacClip(){const r=await j('/api/ui/mac/clipboard');$('macclip').textContent=r.ok?r.text:('Error: '+r.error);addActivity('clip','Fetched Mac clipboard');refresh()}
async function setMacClip(){log(await j('/api/ui/mac/clipboard',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({text:$('clipText').value})}));addActivity('clip','Set Mac clipboard');refresh()}
function sendPhoneClip(){act('/api/clipboard',{text:$('clipText').value})}
for(const k of['phoneTlsFingerprint','macTlsFingerprint','serverTlsFingerprint'])$(k).addEventListener('input',e=>e.target.dataset.dirty='1');
function validFp(v){const n=v.replace(/[:\s]/g,'');return n===''||/^[0-9a-fA-F]{64}$/.test(n)}
async function saveSettings(){for(const[k,label]of[['phoneTlsFingerprint','Phone'],['macTlsFingerprint','Mac'],['serverTlsFingerprint','CybermanServer']]){if(!validFp($(k).value)){$('setMsg').textContent='Error: '+label+' TLS fingerprint must be 64 hex characters (colons ok) — check for an extra or missing character. Nothing saved; your entries are kept.';return}}
 let resp,data;
 try{resp=await fetch('/api/ui/settings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({phoneHost:$('phoneHost').value,phoneToken:$('phoneToken').value,phoneTlsFingerprint:$('phoneTlsFingerprint').value,macHost:$('macHost').value,macToken:$('macToken').value,macTlsFingerprint:$('macTlsFingerprint').value,serverHost:$('serverHost').value,serverToken:$('serverToken').value,serverTlsFingerprint:$('serverTlsFingerprint').value,macCameraDevice:parseInt($('macCameraDevice').value||'0',10)||0})});
 data=await resp.json().catch(()=>null)}catch(e){$('setMsg').textContent='Error: could not reach Command Center — nothing saved; your entries are kept.';return}
 if(!resp.ok||!data||data.ok!==true){$('setMsg').textContent='Error: '+((data&&data.error)||('save failed (HTTP '+resp.status+')'))+' — nothing saved; your entries are kept.';return}
 $('setMsg').textContent='Saved.';addActivity('settings','Settings saved');
 for(const k of['phoneTlsFingerprint','macTlsFingerprint','serverTlsFingerprint'])delete $(k).dataset.dirty;
 /* clear credentials only after confirmed successful persistence */
 $('phoneToken').value='';$('macToken').value='';$('serverToken').value='';refresh()}
async function testServer(){$('setMsg').textContent='Testing CybermanServer with saved settings…';const r=await j('/api/ui/server/test',{method:'POST'});$('setMsg').textContent=r.ok?('CybermanServer connected'+(r.version!=null?' — v'+r.version:'')+'.'):('CybermanServer test failed: '+(r.error||'unknown error'));if(r.ok)addActivity('settings','CybermanServer test passed');refresh()}
function reconnectMac(){addActivity('mac','Mac Agent reconnect check');refresh()}

/* CybermanServer (iPhone 7) */
function fmtBytes(n){if(n==null)return '—';if(n<1024)return n+' B';if(n<1048576)return (n/1024).toFixed(1)+' KB';if(n<1073741824)return (n/1048576).toFixed(1)+' MB';return (n/1073741824).toFixed(2)+' GB'}
function renderServer(s){
 const sec=s.server||{connected:false,reason:'unknown'};
 const d=sec.connected?(sec.data||{}):null;
 const batt=d&&d.battery?d.battery:{};
 strip('stripServer',sec.connected?'on':'off',sec.connected?'Connected':'Not Connected');
 $('stripServerBatt').textContent=batt.percent!=null?batt.percent+'%':'';
 svc('svcServer',sec.connected,false);
 transition('server',sec.connected,'sys','CybermanServer connected','CybermanServer unreachable');
 $('serverPill').innerHTML=sec.connected?'<span class="pillok">Connected</span>':'<span class="pilloff">Not connected</span>';
 const host=s.settings&&s.settings.serverHost?s.settings.serverHost:'';
 const port=s.settings&&s.settings.serverPort?s.settings.serverPort:8000;
 /* dashboard/lights open on the isolated proxy origin (separate
    loopback port from status), never this privileged origin and
    never direct to the iPhone; token stays server-side */
 const po=/^http:\/\/127\.0\.0\.1:\d+$/.test(s.serverProxyOrigin||'')?s.serverProxyOrigin:'';
 $('serverDashLink').href=po?po+'/':'#';
 $('serverLightsLink').href=po?po+'/lights/':'#';
 if(sec.connected&&d){
  const st=d.storage||{};
  $('serverKv').innerHTML=kv([
   ['Battery',batt.percent!=null?batt.percent+'% · '+(batt.text||''):'—'],
   ['Uptime',d.uptimeText||fmtUptime(d.uptimeSeconds)],
   ['Storage',st.text||'—'],
   ['Load',Array.isArray(d.load)?d.load.map(x=>Number(x).toFixed(2)).join(' '):'—'],
   ['Address',(d.address||host)+':'+(d.port||port)],
   ['Version','CybermanServer v'+(d.version!=null?d.version:'?')+' · '+(d.system||'')+' · Python '+(d.python||'')]])+details(d);
 }else{
  $('serverKv').innerHTML=kv([['Status','<span class="bad">Not connected</span>',true],['Reason',sec.reason||'unreachable']]);
 }
}
async function refreshServer(){await refresh();loadServerFiles()}
async function loadServerFiles(){
 const el=$('serverFiles');
 try{
  const r=await j('/api/ui/server/files');
  if(!r.ok){el.innerHTML='<span class="bad">Not connected</span> — '+esc(r.error||'unreachable');return}
  if(!r.files.length){el.innerHTML='<div class="muted">No files hosted yet.</div>';return}
  el.innerHTML='<div class="filelist">'+r.files.map(f=>{
   const img=/\.(jpe?g|png|gif|webp)$/i.test(f.name);
   const when=f.modified?new Date(f.modified*1000).toLocaleString():'';
   return '<div class="filerow">'+(img?'<img alt="" loading="lazy" src="/api/ui/server/download?thumb=1&name='+encodeURIComponent(f.name)+'">':'<span></span>')+
    '<span class="ftext"><span class="fname" title="'+esc(f.name)+'">'+esc(f.name)+'</span>'+
    '<span class="fmeta">'+fmtBytes(f.size)+(when?' · '+esc(when):'')+'</span></span>'+
    '<a class="save" href="/api/ui/server/download?name='+encodeURIComponent(f.name)+'">Download</a></div>';
  }).join('')+'</div>';
 }catch(e){el.innerHTML='<span class="bad">Not connected</span> — CybermanServer unreachable.'}
}
async function uploadServerFile(){
 const inp=$('serverUploadFile');
 if(!inp.files||!inp.files.length){$('serverUploadMsg').textContent='Pick a file first.';return}
 const fd=new FormData();fd.append('file',inp.files[0]);
 $('serverUploadMsg').textContent='Uploading '+inp.files[0].name+'…';
 try{
  const r=await j('/api/ui/server/upload',{method:'POST',body:fd});
  $('serverUploadMsg').textContent=r.ok?('Uploaded '+r.name+' ('+fmtBytes(r.size)+').'):('Error: '+(r.error||'upload failed'));
  if(r.ok){addActivity('sys','Uploaded '+r.name+' to CybermanServer');inp.value='';$('serverUploadName').textContent='No file chosen';loadServerFiles()}
 }catch(e){$('serverUploadMsg').textContent='Error: upload failed — CybermanServer unreachable.'}
}
loadServerFiles();
/* Recent alerts inside the camera cards (no separate alerts card):
   Mac strip = local Mac snapshots/clips; Phone strip = phone
   alerts (source phone, merged by the server from the phone API;
   legacy CybermanServer phone-motion copies still count), silently
   empty when unreachable. Video alerts (type video) tile with
   their thumbnail + play badge; tapping opens the lightbox
   (video player for clips, image for photos) with download. */
let cameraAlerts=[],alertHistoryKind='mac',alertHistoryPage=0;const ALERT_PAGE=12,RECENT_ALERTS=3;
function alertSrc(a){return '/api/camera/alert/'+(a.source==='server'?'server':a.source==='phone'?'phone':'local')+'?name='+encodeURIComponent(a.name)}
function alertThumbSrc(a){if(a.thumbnailName)return '/api/camera/alert/'+(a.source==='server'?'server':a.source==='phone'?'phone':'local')+'?name='+encodeURIComponent(a.thumbnailName);return a.type==='video'?'':alertSrc(a)}
function alertKind(a){if(a.source==='phone')return 'phone';if(a.source==='mac')return 'mac';const n=(a.name||'').toLowerCase();if(n.indexOf('cyberman-motion-')===0||n.indexOf('phone-')===0)return 'phone';if(n.indexOf('mac-motion-')===0||n.indexOf('mac-')===0)return 'mac';return 'other'}
function alertMeta(a){return a.type==='video'?('▶ '+(a.durationSec?a.durationSec+'s · ':'')+fmtBytes(a.size)):fmtBytes(a.size)}
function alertTileImg(a){const src=alertThumbSrc(a);return (src?'<img alt="" loading="lazy" src="'+src+'">':'<span class="nothumb">▶</span>')+(a.type==='video'?'<span class="videobadge">▶'+(a.durationSec?' '+a.durationSec+'s':'')+'</span>':'')}
function alertsFor(kind){return cameraAlerts.filter(a=>alertKind(a)===kind)}
function alertSrcLabel(a){return alertKind(a)==='phone'?'Phone Camera':'Mac Camera'}
function alertWhen(ms){if(!ms)return '';const d=new Date(ms),now=new Date();let h=d.getHours();const ap=h>=12?'PM':'AM';h=h%12||12;const t=h+':'+String(d.getMinutes()).padStart(2,'0')+' '+ap;const day=new Date(d.getFullYear(),d.getMonth(),d.getDate()),today=new Date(now.getFullYear(),now.getMonth(),now.getDate());const diff=Math.round((today-day)/86400000);if(diff===0)return 'Today '+t;if(diff===1)return 'Yesterday '+t;const mon=['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];return mon[d.getMonth()]+' '+d.getDate()+(d.getFullYear()!==now.getFullYear()?', '+d.getFullYear():'')+', '+t}
async function loadCameraAlerts(){
 try{
  const r=await j('/api/camera/alerts');
  cameraAlerts=(r&&r.alerts)||[];
  /* local-first: Mac snapshots always show; phone snapshots merge in silently when CybermanServer is reachable (no offline nag) */
  renderRecentAlerts();
  if($('alertHistory').classList.contains('open'))renderAlertHistory();
 }catch(e){/* keep last strips; next refresh retries */}
}
function renderRecentAlerts(){
 [['mac','macAlertStrip','No Mac alerts yet'],['phone','phoneAlertStrip','No phone alerts yet']].forEach(cfg=>{
  const el=$(cfg[1]);if(!el)return;
  const list=alertsFor(cfg[0]).slice(0,RECENT_ALERTS);
  if(!list.length){el.innerHTML='<span class="muted">'+cfg[2]+'</span>';return}
  el.innerHTML=list.map(a=>'<button type="button" class="rathumb" onclick="openCameraAlert('+cameraAlerts.indexOf(a)+')" title="'+esc(a.name)+'">'+alertTileImg(a)+'<span>'+esc((alertWhen(a.timeUnixMs)||a.name)+(a.type==='video'?' · '+alertMeta(a):''))+'</span></button>').join('');
 });
}
function openAlertHistory(kind){alertHistoryKind=kind;alertHistoryPage=0;$('alertHistoryTitle').textContent=(kind==='phone'?'Phone Camera':'Mac Camera')+' alerts';renderAlertHistory();$('alertHistory').classList.add('open');loadCameraAlerts()}
function closeAlertHistory(){$('alertHistory').classList.remove('open')}
function renderAlertHistory(){
 const el=$('alertHistoryBody');
 const list=alertsFor(alertHistoryKind);
 if(!list.length){el.innerHTML='<div class="muted" style="margin-top:14px">No '+(alertHistoryKind==='phone'?'phone':'Mac')+' camera alerts yet.</div>';$('alertPager').style.display='none';return}
 const pages=Math.ceil(list.length/ALERT_PAGE);
 if(alertHistoryPage>=pages)alertHistoryPage=pages-1;
 const start=alertHistoryPage*ALERT_PAGE;
 el.innerHTML='<div class="alertgrid">'+list.slice(start,start+ALERT_PAGE).map(a=>
  '<div class="alertwrap"><button type="button" class="alertitem" onclick="openCameraAlert('+cameraAlerts.indexOf(a)+')" title="'+esc(a.name)+'">'+
  alertTileImg(a)+
  '<span class="ameta"><span class="atime">'+esc(alertWhen(a.timeUnixMs)||a.name)+'</span>'+
  '<span class="asize">'+esc(alertMeta(a))+' · tap to enlarge / download</span></span></button>'+
  '<button type="button" class="alertdel" onclick="deleteCameraAlert('+cameraAlerts.indexOf(a)+',event)">Delete</button></div>').join('')+'</div>';
 $('alertPager').style.display=pages>1?'flex':'none';
 $('alertPageInfo').textContent='Page '+(alertHistoryPage+1)+' of '+pages+' · showing '+(start+1)+'–'+Math.min(start+ALERT_PAGE,list.length)+' of '+list.length;
 $('alertPrev').disabled=alertHistoryPage<=0;$('alertNext').disabled=alertHistoryPage>=pages-1;
}
function alertHistoryPageGo(d){alertHistoryPage+=d;if(alertHistoryPage<0)alertHistoryPage=0;renderAlertHistory()}
/* Delete one alert (paired photo+video together) from wherever
   it lives: Mac snapshots, phone, or CybermanServer. Confirm
   first — there is no undo. On success drop it locally, then
   refresh from the server so every strip/history agrees. */
let alertDeleting=false;
async function deleteAlertObject(a){
 if(!a||alertDeleting)return false;
 const where=a.source==='phone'?'your phone':a.source==='server'?'CybermanServer':'this Mac';
 if(!confirm('Delete this alert from '+where+'?\n\n'+a.name+(a.thumbnailName?'\n+ '+a.thumbnailName:'')+'\n\nThis cannot be undone.'))return false;
 alertDeleting=true;
 try{
  const r=await j('/api/camera/alert/delete',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({source:a.source,name:a.name,thumbnailName:a.thumbnailName||''})});
  if(!r||!r.ok){alert('Delete failed: '+((r&&r.error)||'unknown error'));return false}
  cameraAlerts=cameraAlerts.filter(x=>x!==a);
  renderRecentAlerts();
  if($('alertHistory').classList.contains('open'))renderAlertHistory();
  loadCameraAlerts();
  return true;
 }catch(e){alert('Delete failed: '+e);return false}
 finally{alertDeleting=false}
}
function deleteCameraAlert(i,ev){if(ev)ev.stopPropagation();deleteAlertObject(cameraAlerts[i])}
async function deleteLightboxAlert(){
 const a=alertLbList[alertLbIndex];if(!a)return;
 if(await deleteAlertObject(a)){
  alertLbList=alertLbList.filter(x=>x!==a);
  if(!alertLbList.length){closeCameraAlert();return}
  if(alertLbIndex>=alertLbList.length)alertLbIndex=alertLbList.length-1;
  renderCameraAlert();
 }
}
/* Enlarged alert navigation: Previous = newer, Next = older,
   through that camera's full loaded alert list (newest first,
   server-capped) whether opened from the Recent strip or from
   View all history. No wrap-around: buttons disable at the ends. */
let alertLbList=[],alertLbIndex=0;
function openCameraAlert(i){
 const a=cameraAlerts[i];if(!a)return;
 const kind=alertKind(a);
 alertLbList=(kind==='mac'||kind==='phone')?alertsFor(kind):[a];
 alertLbIndex=Math.max(0,alertLbList.indexOf(a));
 renderCameraAlert();
 $('alertLightbox').classList.add('open');
}
function stopAlertVideo(){const v=$('alertLightboxVideo');if(!v)return;try{v.pause()}catch(e){}v.removeAttribute('src');v.removeAttribute('poster');try{v.load()}catch(e){}}
function renderCameraAlert(){
 const a=alertLbList[alertLbIndex];if(!a)return;
 const when=a.timeUnixMs?new Date(a.timeUnixMs).toLocaleString():'';
 stopAlertVideo();
 const img=$('alertLightboxImg'),vid=$('alertLightboxVideo');
 if(a.type==='video'){
  img.style.display='none';img.src='';
  vid.style.display='';const poster=alertThumbSrc(a);if(poster)vid.poster=poster;
  vid.src=alertSrc(a);const pr=vid.play();if(pr&&pr.catch)pr.catch(function(){});
 }else{
  vid.style.display='none';
  img.style.display='';img.src=alertSrc(a);
 }
 $('alertLightboxCap').textContent=alertSrcLabel(a)+(when?' · '+when:'')+' · '+a.name+' · '+(a.type==='video'?('Video'+(a.durationSec?' '+a.durationSec+'s':'')+' · '):'Photo · ')+fmtBytes(a.size);
 const dl=$('alertLightboxDownload');dl.href=alertSrc(a)+'&download=1';dl.setAttribute('download',a.name);
 $('alertLbCount').textContent=(alertLbIndex+1)+' of '+alertLbList.length;
 $('alertLbPrev').disabled=alertLbIndex<=0;
 $('alertLbNext').disabled=alertLbIndex>=alertLbList.length-1;
}
function cameraAlertNav(d){
 const n=alertLbIndex+d;
 if(n<0||n>=alertLbList.length)return;
 alertLbIndex=n;renderCameraAlert();
}
function closeCameraAlert(){stopAlertVideo();$('alertLightbox').classList.remove('open');$('alertLightboxImg').src=''}
document.addEventListener('keydown',e=>{
 if($('alertLightbox').classList.contains('open')){
  if(e.key==='Escape')closeCameraAlert();
  else if(e.key==='ArrowLeft')cameraAlertNav(-1);
  else if(e.key==='ArrowRight')cameraAlertNav(1);
 }else if(e.key==='Escape')closeAlertHistory();
});
loadCameraAlerts();setInterval(loadCameraAlerts,60000);
/* cameras */
/* Camera status: one human line only (e.g. "Off • Alerts 2 •
   Last motion 1:15 PM • Saved on Mac"). Full paths, server/watch
   results and errors live behind the Details button only. */
const camDetailsOpen={phone:false,mac:false};
function toggleCamDetails(kind){
 camDetailsOpen[kind]=!camDetailsOpen[kind];
 const btn=$(kind==='phone'?'phonecamDetailsBtn':'maccamDetailsBtn');
 const panel=$(kind==='phone'?'phonecamDetails':'maccamDetails');
 if(btn)btn.setAttribute('aria-expanded',camDetailsOpen[kind]?'true':'false');
 if(panel)panel.hidden=!camDetailsOpen[kind];
}
function setCamDetails(kind,rows){
 const panel=$(kind==='phone'?'phonecamDetails':'maccamDetails');
 const btn=$(kind==='phone'?'phonecamDetailsBtn':'maccamDetailsBtn');
 const shown=rows.filter(r=>r[1]!==''&&r[1]!=null);
 if(panel){panel.innerHTML=shown.length?shown.map(r=>'<div><b>'+esc(r[0])+':</b> '+esc(r[1])+'</div>').join(''):'<div>No extra detail.</div>';panel.hidden=!camDetailsOpen[kind]}
 if(btn)btn.setAttribute('aria-expanded',camDetailsOpen[kind]?'true':'false');
}
function fmtClock(ms){const d=new Date(ms);let h=d.getHours();const ap=h>=12?'PM':'AM';h=h%12||12;return h+':'+String(d.getMinutes()).padStart(2,'0')+' '+ap}
function camNeedsAttention(note,err){return !!(err||/failed|couldn't|not saved/i.test(note||''))}
function phoneCamSummary(c){
 const armedF=c.armedFacing||(c.armedFront?'front':'rear');
 const liveF=c.liveFacing||(c.liveFront?'front':'rear');
 const parts=[c.armed?('Armed '+armedF):c.live?('Live '+liveF):'Off'];
 if(c.armed&&c.live)parts.push('Live view');
 if(c.motionPaused)parts.push('Motion paused');
 if(c.recording)parts.push('Recording');
 parts.push('Alerts '+(c.alertCount||0));
 if(c.lastMotionAtMs)parts.push('Last motion '+fmtClock(c.lastMotionAtMs));
 if(/saved to CybermanServer/i.test(c.lastAlertNote||''))parts.push('Saved to server');
 if(camNeedsAttention((c.lastAlertNote||'')+' '+(c.lastVideoNote||''),c.lastError))parts.push('Check Details');
 return parts.join(' • ');
}
function macCamSummary(c){
 const parts=[c.armed?'Armed':c.preview?'Live view':'Off'];
 if(c.armed&&c.preview)parts.push('Live view');
 if(c.recording)parts.push('Recording');
 parts.push('Alerts '+(c.alertCount||0));
 if(c.lastMotionAtMs)parts.push('Last motion '+fmtClock(c.lastMotionAtMs));
 if(/saved on Mac:/i.test(c.lastNote||''))parts.push('Saved on Mac');
 else if(/saved to CybermanServer/i.test(c.lastNote||''))parts.push('Saved to server');
 if(camNeedsAttention((c.lastNote||'')+' '+(c.lastVideoNote||''),c.lastError))parts.push('Check Details');
 return parts.join(' • ');
}
function hstat(id,armed,live,alerts){
 const el=$(id);
 el.className='hstat'+(armed?' armed':'');
 el.innerHTML='<span class="dot"></span>'+(armed?'Armed':live?'Live':'Off')+' • Alerts '+(alerts||0);
}
function setSeg(prefix,current,enabled){
 ['low','medium','high'].forEach(v=>{
  const b=$(prefix+'Sens-'+v);if(!b)return;
  const on=(current||'').toLowerCase()===v;
  b.classList.toggle('on',on);
  b.setAttribute('aria-pressed',on?'true':'false');
  b.disabled=!enabled;
 });
}
function captureLabel(v){return v==='photo'?'Photo':v==='video'?'Video':v==='photo_video'?'Photo+Video':''}
function setCaptureSeg(prefix,current,enabled){
 ['photo','photo_video','video'].forEach(v=>{
  const b=$(prefix+'Cap-'+v);if(!b)return;
  const on=(current||'')===v;
  b.classList.toggle('on',on);
  b.setAttribute('aria-pressed',on?'true':'false');
  b.disabled=!enabled;
 });
}
function renderPhoneCam(s){
 const el=$('phonecam');
 if(!s.phone.connected){
  el.innerHTML='<span class="bad">Not connected</span>';
  setSeg('phone',null,false);setCaptureSeg('phone',null,false);
  hstat('phonecamHstat',false,false,0);
  setCamDetails('phone',[['Reason',s.phone.reason||'Phone not connected']]);
  return;
 }
 const c=s.phone.data&&s.phone.data.camera;
 hstat('phonecamHstat',!!(c&&c.armed),!!(c&&c.live),c?c.alertCount:0);
 if(!c){
  setSeg('phone',null,false);setCaptureSeg('phone',null,false);
  el.textContent='Camera not available';
  setCamDetails('phone',[['Update','Update CybermanWatch to v2.0.0 for the security camera.']]);
  return;
 }
 setSeg('phone',c.sensitivity,true);
 setCaptureSeg('phone',c.captureMode,!!captureLabel(c.captureMode));
 el.innerHTML='<span class="'+(c.armed?'armedtxt':'ok')+'">'+esc(phoneCamSummary(c))+'</span>';
 setCamDetails('phone',[
  ['Camera',(c.armed?(c.armedFacing||(c.armedFront?'front':'rear')):c.live?(c.liveFacing||(c.liveFront?'front':'rear')):(c.front?'front':'rear'))+(c.sessionRunning?' · session running':'')],
  ['Motion',c.motionPaused?'Paused while viewing the other camera':(c.sensitivity?('Sensitivity '+c.sensitivity):'')],
  ['Capture',captureLabel(c.captureMode)+(c.recording?' · recording':'')],
  ['Last motion',c.lastMotionAtMs?new Date(c.lastMotionAtMs).toLocaleString():''],
  ['Last alert',c.lastAlertNote||''],
  ['Last video',c.lastVideoNote||''],
  ['Error',c.lastError||'']
 ]);
}
function renderMacCam(c){
 const el=$('maccam');
 if(!c){setSeg('mac',null,false);setCaptureSeg('mac',null,false);el.textContent='Checking…';return}
 setSeg('mac',c.sensitivity,true);
 setCaptureSeg('mac',c.captureMode||'photo_video',true);
 hstat('maccamHstat',!!c.armed,!!c.preview,c.alertCount);
 el.innerHTML='<span class="'+(c.armed?'armedtxt':'ok')+'">'+esc(macCamSummary(c))+'</span>';
 setCamDetails('mac',[
  ['Camera',c.deviceName?(c.deviceName+' ['+c.deviceIndex+']'):''],
  ['State',(c.running?'Camera on':'Camera off')+(c.preview?' · live view on':'')+(c.lanPreview?' · phone live view on':'')],
  ['Motion',c.sensitivity?('Sensitivity '+c.sensitivity):''],
  ['Capture',captureLabel(c.captureMode||'photo_video')+(c.recording?' · recording':'')],
  ['Mac awake',c.awakeHeld?(c.awakeNote||'Mac kept awake while armed; screen can sleep'):''],
  ['Last motion',c.lastMotionAtMs?new Date(c.lastMotionAtMs).toLocaleString():''],
  ['Last alert',c.lastNote||''],
  ['Last video',c.lastVideoNote||''],
  ['Error',c.lastError||''],
  ['ffmpeg',c.ffmpegPath||'']
 ]);
}
async function phoneCam(path,body){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path,body:body||{}})});if(!r.ok)log(r);refresh();return r}
function phoneCamArm(front){addActivity('camera','Phone camera arm '+(front?'front':'rear'));phoneCam('/api/camera/arm',{front:!!front})}
function phoneCamDisarm(){addActivity('camera','Phone camera disarm');phoneCam('/api/camera/disarm',{})}
function phoneCamSensitivity(v){addActivity('camera','Phone camera sensitivity '+v);setSeg('phone',v,true);phoneCam('/api/camera/sensitivity',{sensitivity:v})}
function phoneCamCaptureMode(v){addActivity('camera','Phone camera capture '+captureLabel(v));setCaptureSeg('phone',v,true);phoneCam('/api/camera/capture-mode',{captureMode:v})}
let phoneLiveTimer=null;
function stampNow(){const d=new Date();return d.toLocaleDateString('en-US',{month:'short',day:'numeric',year:'numeric'})+'  '+d.toLocaleTimeString()}
async function phoneLiveStart(front){
 const prev=$('phonecamPreview');
 addActivity('camera','Phone live view started ('+(front?'front':'rear')+')');
 const r=await phoneCam('/api/camera/start',{facing:front?'front':'rear',front:!!front});if(!r.ok)return;
 if(phoneLiveTimer)clearInterval(phoneLiveTimer);
 const tick=async()=>{const f=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/camera/frame',body:{}})});if(f.ok&&f.frameBase64){const src='data:image/jpeg;base64,'+f.frameBase64;let img=prev.querySelector('img');if(!img){img=document.createElement('img');img.alt='Phone live view';prev.insertBefore(img,prev.firstChild)}$('phonecamPh').style.display='none';img.src=src;prev.classList.add('live');$('phonecamStamp').textContent=stampNow();const name='phone-live-'+new Date().toISOString().replace(/[:.]/g,'-')+'.jpg';$('phonecamOut').innerHTML='<a class="save" download="'+name+'" href="'+src+'">Save snapshot (.jpg)</a>';if(f.camera)renderPhoneCam({phone:{connected:true,data:{camera:f.camera}}})}};
 tick();phoneLiveTimer=setInterval(tick,400);
}
async function phoneLiveStop(){const prev=$('phonecamPreview');if(phoneLiveTimer)clearInterval(phoneLiveTimer);phoneLiveTimer=null;await phoneCam('/api/camera/stop',{});$('phonecamOut').innerHTML='';prev.classList.remove('live');const img=prev.querySelector('img');if(img)img.remove();$('phonecamPh').style.display=''}
async function macCam(path,body){const r=await j(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body||{})});if(!r.ok&&r.error)log(r.error);renderMacCam(r.macCamera);refresh();return r}
function macCamArm(on){addActivity('camera','Mac camera '+(on?'arm':'disarm'));macCam('/api/ui/maccamera/arm',{on:!!on})}
function macCamSensitivity(v){addActivity('camera','Mac camera sensitivity '+v);setSeg('mac',v,true);macCam('/api/ui/maccamera/sensitivity',{sensitivity:v})}
function macCamCaptureMode(v){addActivity('camera','Mac camera capture '+captureLabel(v));setCaptureSeg('mac',v,true);macCam('/api/ui/maccamera/capture-mode',{captureMode:v})}
let macPreviewTimer=null;
async function macPreview(on){
 const prev=$('maccamPreview');
 if(!on){if(macPreviewTimer)clearInterval(macPreviewTimer);macPreviewTimer=null;await macCam('/api/ui/maccamera/preview',{on:false});prev.classList.remove('live');const img=prev.querySelector('img');if(img)img.remove();$('maccamPh').style.display='';return}
 addActivity('camera','Mac camera live view started');
 await macCam('/api/ui/maccamera/preview',{on:true});
 if(macPreviewTimer)clearInterval(macPreviewTimer);
 const tick=async()=>{const f=await j('/api/ui/maccamera/frame');if(f.ok&&f.frameBase64){let img=prev.querySelector('img');if(!img){img=document.createElement('img');img.alt='Mac camera live view';prev.insertBefore(img,prev.firstChild)}$('maccamPh').style.display='none';img.src='data:image/jpeg;base64,'+f.frameBase64;prev.classList.add('live');$('maccamStamp').textContent=stampNow()}renderMacCam(f.macCamera)};
 tick();macPreviewTimer=setInterval(tick,500);
}
async function macSnapshot(){const r=await macCam('/api/ui/maccamera/snapshot',{});if(r.ok&&r.frameBase64){const a=document.createElement('a');a.download=r.name||'mac-snapshot.jpg';a.href='data:image/jpeg;base64,'+r.frameBase64;a.click();log('Saved on Mac');addActivity('camera','Mac snapshot saved')}}
/* music player */
let np=null,npAt=0,npTrackKey='',lyricLines=null;
const PLAY_PATH='M8 5v14l11-7z',PAUSE_PATH='M7 5h3.6v14H7zM13.4 5H17v14h-3.6z';
function fmtMs(ms){if(ms==null||ms<0)return '';const s=Math.floor(ms/1000);return Math.floor(s/60)+':'+String(s%60).padStart(2,'0')}
function npPosition(){if(!np||np.positionMs==null)return null;let p=np.positionMs;if(np.playing)p+=Date.now()-npAt;if(np.durationMs)p=Math.min(p,np.durationMs);return p}
async function music(a){addActivity('music','Music: '+a);const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music',body:{action:a}})});if(!r.ok)log(r);setTimeout(pollNowPlaying,700)}
async function setVolume(v){$('npVolPct').textContent=v+'%';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music',body:{action:'setVolume',level:parseInt(v,10)}})});if(!r.ok)log(r)}
async function pollNowPlaying(){
 const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/music/nowplaying',body:{}})});
 if(!r.ok||!r.nowPlaying)return;
 np=r.nowPlaying;npAt=Date.now();
 $('npTitle').textContent=np.title||(np.hasSession?'Unknown track':'Nothing playing');
 $('npArtist').textContent=np.artist||'—';
 $('npAlbum').textContent=[np.album,np.app].filter(Boolean).join(' · ');
 $('npPlayIcon').innerHTML='<path d="'+(np.playing?PAUSE_PATH:PLAY_PATH)+'"/>';
 const art=safeImageBase64(np.artBase64);if(art){const img=document.createElement('img');img.alt='Album art';img.src='data:image/jpeg;base64,'+art;$('npArt').replaceChildren(img)}else{$('npArt').innerHTML=ART_PLACEHOLDER}
 if(np.volumePercent!=null&&document.activeElement!==$('npVol')){$('npVol').value=np.volumePercent;$('npVolPct').textContent=np.volumePercent+'%'}
 const key=(np.title||'')+'|'+(np.artist||'');
 if(key!==npTrackKey){const had=npTrackKey!=='';npTrackKey=key;if(had&&np.title)addActivity('music','Now playing: '+(np.artist?np.artist+' — ':'')+np.title);fetchLyrics();if(!np.artBase64)fetchArtwork(key)}
 renderProgress();renderVideoStatus();
}
function renderProgress(){
 const p=npPosition();
 $('npPos').textContent=fmtMs(p)||'0:00';
 $('npDur').textContent=np&&np.durationMs?fmtMs(np.durationMs):'';
 $('npBar').style.width=(p!=null&&np&&np.durationMs)?(100*p/np.durationMs)+'%':'0%';
 highlightLyric(p);
}
const ART_PLACEHOLDER='<svg width="52" height="52" viewBox="0 0 24 24" fill="none" stroke="#2ce8d5" stroke-width="1.4"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.6" fill="#2ce8d5" stroke="none"/><path d="M12 3a9 9 0 0 1 7.8 4.5M12 21a9 9 0 0 1-7.8-4.5" stroke-linecap="round"/></svg>';
async function fetchArtwork(key){
 $('npArt').innerHTML=ART_PLACEHOLDER;
 if(!np||!np.title||!np.artist)return;
 const q='title='+encodeURIComponent(np.title)+'&artist='+encodeURIComponent(np.artist)+'&album='+encodeURIComponent(np.album||'')+'&duration='+encodeURIComponent(np.durationMs?Math.round(np.durationMs/1000):0);
 try{const r=await j('/api/ui/artwork?'+q);
  if(key===npTrackKey&&r.artwork&&r.artwork.found){const url=safeArtworkURL(r.artwork.url);if(url){const img=document.createElement('img');img.alt='Album art';img.src=url;$('npArt').replaceChildren(img)}}
 }catch(e){/* placeholder stays */}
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
/* website video (v1.8.9): phone via /api/video proxy, Mac local */
let macVideoState=null,videoMsg='',videoMsgTimer=null;
function phoneVideoLabel(){
 if(!np)return '';
 const v=np.video||{};
 const app=np.videoApp||v.app||(np.isVideo?np.app:'');
 const title=np.videoTitle||v.title||(np.isVideo?np.title:'');
 if(!app&&!title)return '';
 return 'Phone: '+[app,title].filter(Boolean).join(' — ');
}
function renderVideoStatus(){
 const el=$('videoStatus');if(!el)return;
 if(videoMsg){el.textContent=videoMsg;el.title=videoMsg;return}
 const parts=[];
 const pv=phoneVideoLabel();if(pv)parts.push(pv);
 if(macVideoState&&macVideoState.ok)parts.push('Mac: '+(macVideoState.frontmostApp||'—')+(macVideoState.volume!=null&&macVideoState.volume>=0?' · vol '+macVideoState.volume+'%':''));
 else if(macVideoState&&macVideoState.error)parts.push('Mac: '+macVideoState.error);
 el.textContent=parts.length?parts.join('  ·  '):'—';
 el.title=el.textContent;
}
function showVideoMsg(m){videoMsg=m;renderVideoStatus();if(videoMsgTimer)clearTimeout(videoMsgTimer);videoMsgTimer=setTimeout(()=>{videoMsg='';renderVideoStatus()},6000)}
async function pollMacVideo(){try{macVideoState=await j('/api/ui/video/mac/status')}catch(e){macVideoState=null}renderVideoStatus()}
async function phoneVideo(a){
 const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/video',body:{action:a}})});
 log(r);addActivity('music','Phone video: '+a+(r.ok?'':' (failed)'));
 showVideoMsg(r.ok?(r.message||('Phone video: '+a)):('Phone video: '+(r.error||'failed')));
 setTimeout(pollNowPlaying,700);
}
async function macVideo(a){
 const r=await j('/api/ui/video/mac',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:a})});
 log(r);addActivity('music','Mac video: '+a+(r.ok?'':' (failed)'));
 showVideoMsg(r.ok?(r.message||('Mac video: '+a)):('Mac video: '+(r.error||'failed')));
 pollMacVideo();
}
refresh();setInterval(refresh,15000);
pollNowPlaying();setInterval(pollNowPlaying,5000);setInterval(renderProgress,1000);
</script></body></html>`

// renderUI stamps the single version.Version constant into every version
// spot in the page (header badge, sidebar, About, JS fallback).
func renderUI() string {
	return strings.ReplaceAll(uiHTML, "__CC_VERSION__", version.Version)
}
