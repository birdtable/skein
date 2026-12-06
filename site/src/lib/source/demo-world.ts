// @ts-nocheck: the reference's generator, copied line for line (test/generator.test.mjs holds it
// to the reference); typing it would make it drift from what it is held to.
// The example data behind ?demo=1: the approved design's own generator, from
// site/test/reference/view.html, in the reference's order and its own form, so that with
// the same seed and clock it makes the same world, number for number. The
// page reads it only in the contract's shapes (demo.ts); nothing here is read from the
// machine. Where the generator reads the page (an agent's x on the graph, replay, the window)
// it asks through hooks. Kept as the reference writes it, so a diff against the reference
// reads: prettier leaves it alone, and check-layers lists it over 300 lines by name.

export interface Hooks {
    xOf(id: string): number | null
    past(): boolean
    T(): number
    visible(id: string): boolean
    W(): number
    liveEnd(): number
}

// prettier-ignore
export function world(QUERY: URLSearchParams, hooks: Hooks): any {
  const liveEnd=()=>hooks.liveEnd(), W=()=>hooks.W();
  const LIVEEV=[];
  const ST = {
    working: {w:'working',        tone:'good',   says:'taking turns'},
    waiting: {w:'waiting on you', tone:'attn',   says:'needs an answer or a permission before it can go on'},
    idle:    {w:'idle',           tone:'',       says:'running, with nothing to do'},
    starting:{w:'starting',       tone:'action', says:'being started from the roster'},
    queued:  {w:'queued',         tone:'',       says:'declared, waiting for room under the cap or its team share'},
    standing:{w:'standing down',  tone:'attn',   says:'/standdown sent: committing, pushing, writing its NOW line'},
    held:    {w:'held by you',    tone:'',       says:'stopped by a person (skein stop): only skein start or up brings it back'},
    asleep:  {w:'asleep',         tone:'',       says:'closed after an idle stand-down; a note to it wakes it'},
    exited:  {w:'exited',         tone:'',       says:'stood down cleanly, its session can be resumed'},
    crashed: {w:'stopped unexpectedly', tone:'bad', says:'its session ended without standing down'},
    done:    {w:'done',           tone:'',       says:'a throwaway agent that finished and was cleaned up'},
    unknown: {w:'unknown',        tone:'attn',   says:'its record could not be read; never shown as idle'},
    notstarted:{w:'not started',  tone:'',       says:'declared in the roster, never ran'}
  };
  const ORDER = ['working','waiting','starting','standing','idle','queued','held','asleep','crashed','exited','done','unknown','notstarted'];
  const RUNNING = new Set(['working','waiting','idle','starting','standing']);

  const A = [
    {id:'orch',n:'Orchestrator',role:'hub',team:'hub',up:'operator',x:1000,y:130,s:'working',acct:'claude:work',model:'opus',lim:400,ctx:214,w:1.21,rr:98,cmp:0,ticket:'routing the night queue',wt:'~/git-repositories/northwind/acme-model',sid:'e3fa3966',beat:1.15,big:true},
    {id:'stew',n:'Process Steward',role:'oversight',team:'—',up:'operator',x:1440,y:120,s:'idle',acct:'claude:work',model:'opus',lim:200,ctx:121,w:.14,rr:31,cmp:0,ticket:'reading the run logs',wt:'~/.superset/worktrees/acme-model/process-checker',sid:'8e849c56',since:6},
    {id:'invl',n:'Warehouse Lead',role:'lead',team:'warehouse',up:'Orchestrator',x:240,y:330,s:'waiting',acct:'claude:work',model:'opus',lim:300,ctx:142,w:.31,rr:44,cmp:0,ticket:'acme-stock-api#490: version placement, debatable',ask:'Approve the move of acme-stock-api#490 into v1? (operator page)',wt:'~/.superset/worktrees/acme-stock-api/warehouse-lead',sid:'096cd842',since:9},
    {id:'invs',n:'Warehouse Service',role:'builder',team:'warehouse',up:'Warehouse Lead',x:150,y:470,s:'working',acct:'claude:work',model:'opus',lim:300,ctx:188,w:.62,rr:117,cmp:1,ticket:'acme-stock-api#215 withdraw re-plans offerings',wt:'~/.superset/worktrees/acme-stock-api/acme-stock-api',sid:'091e2c95',beat:1.0},
    {id:'labl',n:'Label Service',role:'builder',team:'warehouse',up:'Warehouse Lead',x:330,y:470,s:'standing',acct:'claude:work',model:'opus',lim:300,ctx:233,w:.22,rr:39,cmp:0,ticket:'acme-label-api#241 merged',wt:'~/.superset/worktrees/acme-label-api/acme-label-api',sid:'fc4f8c91',stand:'pushing, 31 s in'},
    {id:'extn',n:'Extension Service',role:'builder',team:'warehouse',up:'Warehouse Lead',x:130,y:610,s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:0,rr:0,cmp:0,ticket:'—',wt:'~/.superset/worktrees/acme-extras-api/fabulous-forest',sid:'ad43b963',nowline:'NOW (Extension Service): idle · open: none',at:'10:52'},
    {id:'scout',n:'scout-7c21',kind:'scout',role:'throwaway scout',team:'warehouse',up:'Warehouse Service',x:300,y:620,s:'working',throw:true,acct:'claude:team',model:'sonnet',lim:150,ctx:64,w:.09,rr:12,cmp:0,ticket:'find why the label tier flakes under load',wt:'~/.superset/worktrees/acme-stock-api/scout-7c21',sid:'5d2e0a19',ttl:'14:40',beat:1.6},
    {id:'uil',n:'UI Lead',role:'lead',team:'ui',up:'Orchestrator',x:640,y:330,s:'idle',acct:'claude:team',model:'opus',lim:300,ctx:96,w:.18,rr:22,cmp:0,ticket:'owner-review sequence',wt:'~/.superset/worktrees/acme-ui-web/ui-lead',sid:'c4dde13c',since:3},
    {id:'orbd',n:'Summit Developer',role:'builder',team:'ui',up:'UI Lead',x:550,y:470,s:'working',acct:'claude:team',model:'opus',lim:400,ctx:362,w:.88,rr:141,cmp:2,ticket:'acme-ui-web#162 dev slot, the photos flow',wt:'~/.superset/worktrees/acme-ui-web/summit-developer',sid:'b6c5cc62',beat:.9},
    {id:'orbg',n:'Summit Designer',role:'designer',team:'ui',up:'UI Lead',x:730,y:470,s:'held',acct:'—',model:'opus',lim:400,ctx:0,w:.11,rr:19,cmp:0,ticket:'owner-commented boards',wt:'~/.superset/worktrees/acme-ui-web/iced-sail',sid:'b55255cc',nowline:'NOW (Summit Designer): boards revised · waiting for the operator review · open: none',hold:'held: the owner-review hold, until the operator reviews',at:'10:52'},
    {id:'spl',n:'Order-Run Lead',role:'lead',team:'order-run',up:'Orchestrator',x:1040,y:330,s:'idle',acct:'claude:work',model:'opus',lim:300,ctx:118,w:.2,rr:35,cmp:0,ticket:'#206 rollout order',wt:'~/.superset/worktrees/acme-catalog-api/order-run-lead',sid:'083b2658',since:4},
    {id:'list',n:'Listing Service',role:'builder',team:'order-run',up:'Order-Run Lead',x:950,y:470,s:'starting',acct:'claude:work',model:'opus',lim:300,ctx:44,w:0,rr:0,cmp:0,ticket:'acme-catalog-api#206 deploy window',wt:'~/git-repositories/northwind/acme-catalog-api',sid:'—',start:'started by Order-Run Lead, 6 s ago'},
    {id:'bazaar',n:'Bazaar Adapter',role:'builder',team:'order-run',up:'Order-Run Lead',x:1130,y:470,s:'working',acct:'claude:spare',model:'opus',lim:300,ctx:241,w:.54,rr:96,cmp:0,ticket:'acme-catalog-api#217 evidence, then acme-market-adapter#7',wt:'~/git-repositories/northwind/acme-market-adapter',sid:'93d74fe4',beat:1.3},
    {id:'shop',n:'Kiosk Adapter',role:'builder',team:'order-run',up:'Order-Run Lead',x:895,y:610,s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:0,rr:0,cmp:0,ticket:'—',wt:'~/git-repositories/northwind/acme-kiosk-adapter',sid:'39099590',nowline:'NOW (Kiosk Adapter): idle · open: none',at:'10:52'},
    {id:'rev',n:'reviewer-3b1e',kind:'reviewer',role:'throwaway reviewer',team:'order-run',up:'Order-Run Lead',x:1170,y:620,s:'done',throw:true,acct:'—',model:'sonnet',lim:150,ctx:0,w:.04,rr:6,cmp:0,ticket:'reviewed feat/206-withdraw: 2 findings, sent to Order-Run Lead',wt:'read-only',sid:'7a01c3e4',at:'12:51'},
    {id:'pfl',n:'Platform Lead',role:'lead',team:'platform',up:'Orchestrator',x:1440,y:330,s:'idle',acct:'claude:work',model:'opus',lim:300,ctx:77,w:.12,rr:18,cmp:0,ticket:'acme-authz-kit#11 rollout',wt:'~/.superset/worktrees/acme-keys-api/platform-lead',sid:'7a7fa650',since:12},
    {id:'auth',n:'Auth Service',role:'builder',team:'platform',up:'Platform Lead',x:1350,y:470,s:'working',acct:'claude:work',model:'opus',lim:300,ctx:203,w:.47,rr:82,cmp:0,ticket:'acme-keys-api#65 re-go',wt:'~/git-repositories/northwind/acme-keys-api',sid:'9e05a19e',beat:1.1},
    {id:'file',n:'File Service',role:'builder',team:'platform',up:'Platform Lead',x:1530,y:470,s:'queued',acct:'—',model:'opus',lim:300,ctx:0,w:.08,rr:14,cmp:0,ticket:'acme-files-api#14',wt:'~/git-repositories/northwind/acme-files-api',sid:'858fbc66',nowline:'NOW (File Service): #14 parked branch · open: none',queue:'waiting for room: platform has 1 of its share of 1 in use'},
    {id:'cfd',n:'Cloud Foundation',role:'builder',team:'platform',up:'Platform Lead',x:1295,y:610,s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:0,rr:0,cmp:0,ticket:'—',wt:'~/git-repositories/northwind/acme-foundation',sid:'51e1dedb',nowline:'NOW (Cloud Foundation): no proposed tickets left · open: none',at:'10:52'},
    {id:'pkg',n:'Package Engineer',role:'package',team:'platform',up:'Platform Lead',x:1585,y:610,s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:.02,rr:3,cmp:0,ticket:'—',wt:'~/.superset/worktrees/acme-foundation/package-lead',sid:'abbc0420',nowline:'NOW (Package Engineer): idle · open: none',at:'10:52'},
    {id:'sales',n:'Sales Service',role:'direct',team:'direct',up:'Orchestrator',x:1745,y:360,s:'crashed',acct:'—',model:'opus',lim:300,ctx:0,w:.17,rr:28,cmp:0,ticket:'acme-deals-api#74',wt:'~/git-repositories/northwind/acme-deals-api',sid:'25af38cd',nowline:'NOW (Sales Service): #74 on the operator page · open: authority line',crash:'ended at 12:31 without standing down: 2 files changed and not pushed',at:'12:31'},
    {id:'party',n:'Party Service',role:'direct',team:'direct',up:'Orchestrator',x:1880,y:470,s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:.05,rr:9,cmp:0,ticket:'acme-guests-api#38',wt:'~/git-repositories/northwind/acme-guests-api',sid:'d9edce0c',nowline:'NOW (Party Service): #38 on the operator page · open: none',at:'10:52'},
    {id:'res',n:'researcher-a91f',kind:'researcher',role:'throwaway researcher',team:'hub',up:'Orchestrator',x:0,y:0,s:'working',throw:true,acct:'claude:team',model:'sonnet',lim:150,ctx:38,w:.03,rr:5,cmp:0,ticket:'compare Superset presets with skein launchers',wt:'read-only',sid:'c91a4f02',ttl:'14:15',beat:1.7},
    {id:'rev2',n:'reviewer-c2d0',kind:'reviewer',role:'throwaway reviewer',team:'platform',up:'Platform Lead',x:0,y:0,s:'starting',throw:true,acct:'claude:team',model:'sonnet',lim:150,ctx:20,w:0,rr:0,cmp:0,ticket:'review acme-keys-api feat/token-client-allowlist',wt:'read-only',sid:'—',ttl:'14:05',start:'started by Platform Lead, 4 s ago'},
    {id:'e2e',n:'E2E',role:'verifier',team:'direct',up:'Orchestrator',x:1760,y:610,s:'working',acct:'claude:team',model:'opus',lim:400,ctx:274,w:.59,rr:104,cmp:1,ticket:'journey S03 against #206',wt:'~/git-repositories/northwind/e2e',sid:'f0085a07',beat:1.15}
  ];
  const Q = QUERY;
  const PROJECT = Q.has('project') ? Q.get('project') : 'northwind';
  const HOME = PROJECT==='' || Q.has('all');
  const PROJ = HOME? 'northwind' : PROJECT;
  const PDEF = { acme:{hub:'Acme Hub'}, wagtail:{hub:'Wagtail Hub'} };
  const mk=(o)=>Object.assign({acct:'—',model:'sonnet',lim:200,ctx:0,w:.02,rr:3,cmp:0,ticket:'—',wt:'~/git-repositories/'+PROJ,sid:Math.random().toString(16).slice(2,10)},o);
  if(PROJ==='acme'){ A.length=0; A.push(mk({id:'orch',n:'Acme Hub',role:'hub',team:'hub',up:'operator',s:'idle',acct:'claude:team',ctx:61,ticket:'nothing queued',big:true,since:41}), mk({id:'acl',n:'Core Lead',role:'lead',team:'core',up:'Acme Hub',s:'idle',acct:'claude:team',ctx:44,ticket:'acme-core#12 review',since:38}), mk({id:'acs',n:'Core Service',role:'builder',team:'core',up:'Core Lead',s:'idle',acct:'claude:team',ctx:30,ticket:'acme-core#12',since:52})); }
  if(PROJ==='wagtail'){ A.length=0; A.push(mk({id:'orch',n:'Wagtail Hub',role:'hub',team:'hub',up:'operator',s:'working',acct:'claude:spare',lim:300,ctx:140,ticket:'nightly ingest backfill',big:true,beat:1.2}), mk({id:'jds',n:'Ingest Service',role:'builder',team:'direct',up:'Wagtail Hub',s:'exited',nowline:'NOW (Ingest Service): backfill 3 of 5 · open: none',at:'11:20'})); }
  if(!['northwind','acme','wagtail'].includes(PROJ)){ A.length=0; }
  // Layout: every team box is the same width, the lead at its top centre, builders on a two-column grid, throwaway agents on the last row.
  const LANES = PROJ==='acme'? [['core','acl']] : PROJ==='wagtail'? [['direct',null]] : PROJ==='northwind'? [['warehouse','invl'],['ui','uil'],['order-run','spl'],['platform','pfl'],['direct',null]] : [];
  const LW = 372, GAP=18, LX0=20, LY=300, ROW=150, COLX=96;
  const laneX=(i)=>LX0+i*(LW+GAP);
  LANES.forEach(([team,lead],i)=>{
    const cx=laneX(i)+LW/2, members=A.filter(a=>a.team===team && a.id!==lead && !a.throw), temps=A.filter(a=>a.team===team && a.throw);
    let r0=0;
    if(lead){ const L=A.find(a=>a.id===lead); if(L){ L.x=cx; L.y=LY+58; } } r0=1;
    members.forEach((a,j)=>{ a.x = cx + (j%2? COLX : -COLX); a.y = LY+58 + (r0+Math.floor(j/2))*ROW; });
    const rows = r0 + Math.ceil(members.length/2);
    temps.forEach((a,j)=>{ a.x = cx + (temps.length>1 ? (j%2? COLX:-COLX) : 0); a.y = LY+58 + rows*ROW; });
  });
  [['orch',1000],['stew',1420],['res',720]].forEach(([id,x])=>{ const a=A.find(q=>q.id===id); if(a){ a.x=x; a.y=128; } }); A.forEach(a=>{ if(a.x==null){ a.x=600; a.y=400; } });
  const byName = Object.fromEntries(A.map(a=>[a.n,a])), byId = Object.fromEntries(A.map(a=>[a.id,a]));
  const ACCTS = [{n:'claude:work',h5:71,wk:48,r5:'15:10',rw:'Tue 02:00',active:true,sc:{n:'opus',wk:86}},{n:'claude:team',h5:22,wk:30,r5:'16:40',rw:'Mon 08:00'},{n:'claude:spare',h5:93,wk:61,r5:'13:20',rw:'Mon 08:00'}];
  const STEPS = {
    orch:[['SendMessage','batched checkpoint to the leads'],['sweeper','open needs-ruling by version'],['Read','Order-Run run log, NOW lines'],['Edit','operator page, the C4 card']],
    invs:[['test-runner','integration tier on the baton, 412 tests'],['Edit','src/withdraw.ts, re-plan after zeroing'],['Bash','git push, the phase allows it'],['Read','the offerings planner']],
    scout:[['Bash','docker stats under load, 3 samples'],['Read','testcontainers port wait'],['WebFetch','testcontainers docs, wait strategies'],['Write','findings for Warehouse Service']],
    orbd:[['Edit','PhotosStep.tsx, the first-time gallery'],['test-runner','vitest, 7,720 tests, 3 workers'],['Explore','where the draft is saved'],['Bash','storybook build']],
    bazaar:[['Bash','gh issue comment --body-file evidence.md'],['Read','acme-catalog-api#217 checks'],['Edit','src/sync.ts, revise warehouse'],['test-runner','unit tier, 288 tests']],
    auth:[['Edit','src/authz/actor.ts, validate at write'],['test-runner','gates, 3 tiers'],['Read','ruling 785, option C']],
    e2e:[['Bash','journey S03, real routes, own state'],['Read','teardown accounted-for buckets'],['test-runner','e2e suite, 28 journeys']],
    labl:[['Bash','git push origin main'],['Edit','docs/runs/night.md, NOW line']],
    list:[['Read','the session brief: who I am, my NOW line'],['Bash','git fetch, status']]
  };
  // Messages, as skein would rebuild them: SendMessage calls in the sender's transcript, cross-session messages in the receiver's.
  let MSG = [
    ['08:05','orch','invl','morning queue: #241 first, then #215'],['08:07','invl','labl','take #241, print queue fix'],['08:20','orch','spl','#206 design is ruled, start the staging'],
    ['08:31','uil','orbg','revise the owner-commented boards'],['09:02','e2e','orch','S02 red: teardown 409 on a referenced config'],['09:05','orch','pfl','acme-authz-kit#11 review'],
    ['09:40','spl','bazaar','hold Bazaar writes until #206 lands'],['10:15','orch','sales','#74 goes to the operator page'],['10:31','sales','list','is the shelf id a site reference?'],
    ['10:38','orch','invl','stand down your idle agents for the pause'],['11:05','spl','bazaar','take acme-market-adapter#7'],['11:30','invl','invs','#215 after lunch, the baton is free'],
    ['12:50','orch','res','compare Superset presets with skein launchers'],['13:04','pfl','rev2','review feat/token-client-allowlist'],
    ['12:40','orch','invl','batched checkpoint: #241 merged, #490 to you'],['12:41','invl','orch','#490 placement is debatable, paging it'],
    ['12:43','invl','invs','take #215 next, integration on the baton'],['12:44','invs','scout','find why the label tier flakes under load'],
    ['12:46','orch','spl','#206 rollout: deploy window after E2E S03'],['12:47','spl','list','start for the #206 deploy window'],
    ['12:47','spl','rev','review feat/206-withdraw'],['12:51','rev','spl','2 findings: other zero-writers, a missing re-plan'],
    ['12:52','bazaar','list','is #217 deployed yet?'],['12:53','orch','e2e','run S03 against #206 staged'],
    ['12:55','e2e','orch','S03 green, 28/28'],['12:56','orch','pfl','acme-authz-kit#11: go for auth first'],
    ['12:57','pfl','auth','#65 re-go, validate the actor at the write'],['12:58','uil','orbd','#162 dev slot is yours'],
    ['12:59','invl','labl','#241 merged, stand down'],['13:01','orch','stew','checkpoint: 6 working, 1 waiting on you'],
    ['12:04','orch','spl','#206 staging is green: plan the rollout order'],['12:06','spl','orch','rollout: listing first, then bazaar, kiosk last'],
    ['12:10','orch','pfl','acme-authz-kit#11: hold until #65 is re-reviewed'],['12:12','pfl','orch','holding #11; #65 needs the actor check first'],
    ['12:15','invl','invs','#215: re-plan after zeroing, not before'],['12:18','invs','invl','ack, the re-plan moves after the zero-write'],
    ['12:20','stew','orch','process: 3 dispatches today had no skein assign'],['12:22','orch','stew','agreed, I will ask the leads at the next checkpoint'],
    ['12:25','uil','orbd','photos flow: the gallery comes before upload'],['12:27','orbd','uil','understood, reworking PhotosStep'],
    ['12:31','orch','sales','#74: wait for the operator ruling'],
    ['12:35','invs','labl','is the label tier flaky for you too?'],['12:36','labl','invs','yes, 1 in 5 under load; the port wait looks short'],
    ['13:02','scout','invs','found it: the port wait is 3 s, the tier needs 10'],['13:03','stew','orch','checkpoint read: the one waiting on you is Warehouse Lead'],
    ['13:04','list','bazaar','not yet: #217 deploys in the #206 window, after S03']
  ].map(([t,f,to,s])=>({t,f,to,s}));
  if(PROJ==='acme') MSG=[['09:10','orch','acl','nothing queued today: review acme-core#12 when you can'],['09:12','acl','orch','acme-core#12 reviewed, waiting on the author']].map(([t,f,to,s])=>({t,f,to,s}));
  if(PROJ==='wagtail') MSG=[['10:58','orch','jds','backfill 3 of 5 done, stand down for now'],['11:19','jds','orch','stood down, NOW line on main']].map(([t,f,to,s])=>({t,f,to,s}));
  if(!['northwind','acme','wagtail'].includes(PROJ)) MSG=[];
  // Full text where the transcript has more than the summary line; provenance where only one side's transcript has it.
  const FULL = {
    '12:04 orch spl':'Staging for #206 is green on all three services. Plan the rollout order and tell me the deploy window you want. E2E needs S03 against it before anything goes further.',
    '12:06 spl orch':'Rollout order: acme-catalog-api first, because it owns the withdraw path; then acme-market-adapter; Kiosk last, its adapter is exited. I want the window right after E2E S03 is green.',
    '12:15 invl invs':'For #215 the re-plan has to run after the offerings are zeroed, not before. Otherwise the planner re-creates the offering we just withdrew. Integration tier on the baton when you are ready.',
    '12:20 stew orch':'Process note: three dispatches today went out as plain messages with no skein assign record (Summit Designer, E2E, Sales Service). The panel can only show them as weaker facts. Can the leads record them with skein assign from now on?',
    '12:35 invs labl':'Quick one while the lead is busy: is the label tier flaky for you too? My integration run fails about one time in five on the label container, always on the first request.',
    '12:51 rev spl':'Review of feat/206-withdraw: 2 findings. 1) Two other code paths also write a zero quantity and skip the new guard: the bulk import and the manual correction endpoint. 2) The re-plan is not called after a withdraw that comes from the channel side. Both are small; details are in the review file on the branch.',
    '12:52 bazaar list':'Is #217 deployed yet? I need it live before I can post the evidence on acme-market-adapter#7.',
    '13:02 scout invs':'Found it. The testcontainers wait strategy for the label tier uses a 3 s port wait, but under load the container needs up to 9 s before it accepts connections. Raise the wait to 10 s in the compose file; three runs in a row were green with that. Standing down now.',
    '13:04 list bazaar':'Not yet: #217 goes out in the #206 deploy window, after E2E S03. I will tell you the moment it is live. Next time ask Order-Run Lead, it holds the window.'
  };
  const PVSET = {'12:52 bazaar list':'sent','12:31 orch sales':'sent','13:01 orch stew':'received'};
  const sideways = (m)=>{ const a=byId[m.f], b=byId[m.to]; return !(a.up===b.n || b.up===a.n || (a.up==='operator'&&b.up==='operator')); };
  MSG = MSG.filter(m=>{ const [h,mi]=m.t.split(':').map(Number); return h*60+mi <= 13*60+4; });
  MSG.forEach(m=>{ m.side = sideways(m); m.cost = byId[m.to].ctx || 40; const k=`${m.t} ${m.f} ${m.to}`; if(FULL[k]) m.x=FULL[k]; if(PVSET[k]) m.pv=PVSET[k]; });

  // Assignments, with where each fact came from. The session itself doesn't know: skein reads a lead's `skein assign` record first, then the NOW line, the branch, and the last dispatch message.
  const ASG = {
    invs:{ticket:'acme-stock-api#215', by:'Warehouse Lead', t:'12:43', src:'skein assign', branch:'feat/215-withdraw-replans'},
    labl:{ticket:'acme-label-api#241', by:'Warehouse Lead', t:'09:12', src:'skein assign', branch:'fix/241-print-queue'},
    scout:{ticket:'find why the label tier flakes under load', by:'Warehouse Service', t:'12:44', src:'skein run'},
    orbd:{ticket:'acme-ui-web#162', by:'UI Lead', t:'12:58', src:'skein assign', branch:'feat/162-dev-slot'},
    orbg:{ticket:'owner-commented boards', by:'UI Lead', t:'08:30', src:'dispatch message, no skein assign'},
    list:{ticket:'acme-catalog-api#206', by:'Order-Run Lead', t:'12:47', src:'skein assign', branch:'feat/206-withdraw'},
    bazaar:{ticket:'acme-market-adapter#7', by:'Order-Run Lead', t:'11:05', src:'skein assign', branch:'fix/217-evidence', other:'acme-catalog-api#217 evidence'},
    auth:{ticket:'acme-keys-api#65', by:'Platform Lead', t:'12:57', src:'skein assign', branch:'feat/token-client-allowlist'},
    file:{ticket:'acme-files-api#14', by:'Platform Lead', t:'12:30', src:'skein assign', branch:'fix/enforce-share-access-level'},
    sales:{ticket:'acme-deals-api#74', by:'Orchestrator', t:'10:15', src:'NOW line only, no skein assign'},
    e2e:{ticket:'journey S03 against #206', by:'Orchestrator', t:'12:53', src:'dispatch message, no skein assign'},
    invl:{ticket:'sequence the warehouse queue', by:'Orchestrator', t:'08:05', src:'role card'},
    rev:{ticket:'review feat/206-withdraw', by:'Order-Run Lead', t:'12:47', src:'skein run'},
    rev2:{ticket:'review feat/token-client-allowlist', by:'Platform Lead', t:'13:04', src:'skein run'},
    res:{ticket:'compare Superset presets with skein launchers', by:'Orchestrator', t:'12:50', src:'skein run'}
  };
  const CARD = {
    'service-agent':'You build and track one repository, and report to your lead.',
    lead:'You run one domain\'s agents from the domain\'s home repo: sequencing, not permissions.',
    orchestrator:'You own delivery: tickets, dispatch through the leads, verify, and the operator page.',
    'e2e-verifier':'You prove the cross-service journeys end to end, and your red stands.',
    designer:'You own how the product looks and behaves on screen, and whether each built screen matches its design.',
    'package-engineer':'You build the shared packages under the Platform lead, on branches, and never publish alone.',
    'process-steward':'You observe the fleet and improve the process: lanes, rules, tracking accuracy.',
    reviewer:'You review one branch with a fresh context, report the findings, then stand down.',
    researcher:'You answer one question with sources, report back, then stand down.'
  };
  const OWNS = {orch:['card','orchestrator','the hub: shares, leads, direct teams, the operator page'],stew:['card','process-steward','the methodology and the way of working'],
    invl:['card','lead','acme-stock-api, acme-extras-api, acme-label-api, acme-printer-agent'],invs:['card','service-agent','acme-stock-api'],labl:['card','service-agent','acme-label-api'],extn:['card','service-agent','acme-extras-api'],scout:['card','researcher','one task, for Warehouse Service'],
    uil:['card','lead','acme-ui-web, acme-site-web, acme-design-boards, acme-ui-kit'],orbd:['card','service-agent','acme-ui-web, the UI developer'],orbg:['card','designer','acme-design-boards and the screen ledger'],
    spl:['card','lead','acme-catalog-api, acme-market-adapter, acme-kiosk-adapter, acme-kiosk-theme'],list:['card','service-agent','acme-catalog-api'],bazaar:['card','service-agent','acme-market-adapter'],shop:['card','service-agent','acme-kiosk-adapter'],rev:['card','reviewer','one branch, for Order-Run Lead'],rev2:['card','reviewer','one branch, for Platform Lead'],res:['card','researcher','one question, for the Orchestrator'],
    pfl:['card','lead','acme-keys-api, acme-crew-api, acme-files-api, acme-foundation'],auth:['card','service-agent','acme-keys-api, and acme-crew-api until it has an agent'],file:['card','service-agent','acme-files-api'],cfd:['card','service-agent','acme-foundation'],pkg:['card','package-engineer','acme-components, acme-authz-kit, acme-api-gen, acme-edge-verify'],
    sales:['card','service-agent','acme-deals-api, direct to the hub'],party:['card','service-agent','acme-guests-api, direct to the hub'],e2e:['card','e2e-verifier','the journey suite, direct to the hub']};
  const now = new Date(2026,9,21,13,4,0); const clock=()=>now.toTimeString().slice(0,5);
  A.forEach(a=>{
    a.hist = Array.from({length:30},(_,i)=> a.s==='working' ? Math.max(0, Math.round(3+3*Math.sin(i/2.6+a.x)+Math.random()*2)) : a.s==='waiting' ? (i<22?Math.round(2+Math.random()*3):0) : 0);
    a.log=[]; const st=STEPS[a.id];
    if (st){ for(let i=0;i<4;i++){ const s=st[i%st.length]; a.log.push({t:`12:${String(58-i*3).padStart(2,'0')}`,tool:s[0],d:s[1]}); } a.step=st[0]; a.stepSince=2+Math.floor(Math.random()*5); }
  });
  // Marks per state: the bird's fill, a ring, and a badge. Text always says the state too.
  // ---------- time: the last 30 days, as far back as Claude keeps transcripts (cleanupPeriodDays, 30 by default) ----------
  // Minutes from 30 days before the mock's "now" (Wed 21 Oct 13:04). Everything below is example data, generated with a seeded random so it is the same on every load.
  const DAY = 1440, NOWM=30*DAY, NOWDATE=new Date(2026,9,21,13,4,0), TODAY0=NOWM-(13*60+4), T8=TODAY0+480;
  const p2=(n)=>String(n).padStart(2,'0');
  const dateOf=(m)=> new Date(NOWDATE.getTime()+(m-NOWM)*60000);
  const mclock=(m)=>{ const d=dateOf(m); return `${p2(d.getHours())}:${p2(d.getMinutes())}`; };
  const DOW = ['Sun','Mon','Tue','Wed','Thu','Fri','Sat'], MON=['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];
  const dayStart=(m)=> TODAY0+Math.floor((m-TODAY0)/DAY)*DAY;
  const isToday=(m)=> dayStart(m)===TODAY0;
  const mday=(m)=>{ const d=dateOf(m); return `${DOW[d.getDay()]} ${d.getDate()} ${MON[d.getMonth()]}`; };
  const mdate=(m)=>{ const d=dateOf(m); return `${d.getDate()} ${MON[d.getMonth()]}`; };
  const mwhen=(m)=> isToday(m)? mclock(m) : `${mdate(m)} ${mclock(m)}`;
  const mm=(s)=>{ const [h,mi]=s.split(':').map(Number); return TODAY0+h*60+mi; };
  const om=(s)=>{ const [h,mi]=s.split(':').map(Number); return h*60+mi-480; };
  function rng(seed){ let t=seed>>>0; return ()=>{ t=(t+0x6D2B79F5)>>>0; let r=Math.imul(t^(t>>>15),1|t); r=(r+Math.imul(r^(r>>>7),61|r))^r; return ((r^(r>>>14))>>>0)/4294967296; }; }
  const hash=(s)=>{ let h=2166136261; for(const c of s){ h^=c.charCodeAt(0); h=Math.imul(h,16777619); } return h>>>0; };
  // The pause of ruling 791: Tue 20 Oct 09:12 until the restart on Wed 21 Oct 08:00 (the mock's today). Plus a short hold this morning.
  const PAUSES = [[TODAY0-DAY+9*60+12, T8, 'the ruling 791 pause, 20 Oct 09:12 to 21 Oct 08:00'],[mm('10:38'),mm('11:40'),'a short hold this morning']];
  // periods where no source has data: skein was not running and the transcripts of those sessions are cleaned up
  const GAPS = [[TODAY0-29*DAY+0*60, TODAY0-28*DAY+6*60,'the Mac was asleep; skein not running; transcripts cleaned up'],[TODAY0-16*DAY+14*60, TODAY0-16*DAY+17*60+30,'skein not running; those transcripts are cleaned up']];
  const inGap=(m)=> GAPS.find(([a,b])=>m>=a&&m<b);
  const phaseAt=(m)=> PAUSES.some(([a,b])=>m>=a&&m<b)?'paused':'building';
  // Agents that existed only in the past: they appear when you scrub to their days.
  if(PROJ==='northwind') A.push({id:'usr',n:'User Service',role:'builder',team:'platform',up:'Platform Lead',s:'notstarted',acct:'—',model:'opus',lim:300,ctx:0,w:0,rr:0,cmp:0,ticket:'—',wt:'~/git-repositories/northwind/acme-crew-api',sid:'—',nowline:'declared in the roster, never started'});
  if(PROJ==='northwind') A.push(
    {id:'prn',n:'Printer Agent',role:'builder',team:'warehouse',up:'Warehouse Lead',s:'exited',acct:'—',model:'opus',lim:300,ctx:0,w:.4,rr:60,cmp:0,ticket:'acme-printer-agent#33',wt:'~/git-repositories/northwind/acme-printer-agent',sid:'7c1d02aa',nowline:'NOW (Printer Agent): retired, the print queue moved into acme-label-api · open: none',life:[0,TODAY0-13*DAY+17*60,TODAY0-11*DAY]},
    {id:'sc2',n:'scout-1f9a',kind:'scout',role:'throwaway scout',team:'platform',up:'Auth Service',throw:true,s:'done',acct:'claude:team',model:'sonnet',lim:150,ctx:0,w:.05,rr:8,cmp:0,ticket:'why token refresh 401s after a deploy',wt:'read-only',sid:'31aa90cf',life:[TODAY0-18*DAY+14*60+10,TODAY0-18*DAY+15*60+20,TODAY0-18*DAY+17*60]},
    {id:'rv3',n:'reviewer-88c2',kind:'reviewer',role:'throwaway reviewer',team:'order-run',up:'Order-Run Lead',throw:true,s:'done',acct:'claude:team',model:'sonnet',lim:150,ctx:0,w:.04,rr:6,cmp:0,ticket:'reviewed feat/198-variants: 1 finding',wt:'read-only',sid:'e8d2b711',life:[TODAY0-12*DAY+10*60,TODAY0-12*DAY+10*60+40,TODAY0-12*DAY+13*60]},
    {id:'rs2',n:'researcher-0b7d',kind:'researcher',role:'throwaway researcher',team:'hub',up:'Orchestrator',throw:true,s:'done',acct:'claude:team',model:'sonnet',lim:150,ctx:0,w:.03,rr:5,cmp:0,ticket:'how other fleets stage cross-service deploys',wt:'read-only',sid:'0b7d44e1',life:[TODAY0-7*DAY+16*60,TODAY0-7*DAY+16*60+50,TODAY0-7*DAY+19*60]}
  );
  ['usr'].forEach(id=>{ const a=A.find(x=>x.id===id); if(a){ byId[a.id]=a; byName[a.n]=a; a.hist=Array(30).fill(0); a.log=[]; Object.assign(OWNS,{usr:['card','service-agent','acme-crew-api (declared, Auth Service covers it for now)']}); } });
  A.filter(a=>a.life).forEach(a=>{ byId[a.id]=a; byName[a.n]=a; a.hist=Array(30).fill(0); a.log=[]; });
  Object.assign(OWNS,{prn:['card','service-agent','acme-printer-agent (retired 8 Oct)'],sc2:['card','researcher','one task, for Auth Service'],rv3:['card','reviewer','one branch, for Order-Run Lead'],rs2:['card','researcher','one question, for the Orchestrator']});
  // Sessions outside the roster that messaged a fleet agent (another local Claude session, another project, a cloud session).
  const OUT = PROJ!=='northwind'?[]:[{id:'acmehub',n:'acme · hub',out:true,project:'acme',team:'outside',up:'—',role:'agent of another skein project',s:'idle',kind:'agent of skein project acme',wt:'~/git-repositories/acme',sid:'aa01e3c2',plan:[[-1e9,'idle']]},{id:'visitor',n:'visitor',out:true,team:'outside',up:'—',role:'outside session',s:'idle',kind:'local session, not in the roster',wt:'~/git-repositories/visitor',sid:'4be1d0c7',plan:[[-1e9,'idle']]}];
  OUT.forEach(o=>{ byId[o.id]=o; byName[o.n]=o; });
  const isOut=(id)=> !!(byId[id]&&byId[id].out);
  function todayPlan(a){
    const P = {
      orch:[[0,'idle'],[20,'working'],[150,'idle'],[175,'working']],
      stew:[[0,'idle'],[60,'working'],[110,'idle'],[200,'working'],[280,'idle']],
      invl:[[0,'idle'],[5,'working'],[40,'idle'],[160,'working'],[200,'idle'],[om('12:55'),'waiting']],
      invs:[[0,'exited'],[om('09:10'),'starting'],[om('09:12'),'working'],[om('11:30'),'idle'],[om('12:43'),'working']],
      labl:[[0,'queued'],[om('09:05'),'starting'],[om('09:12'),'working'],[om('12:59'),'standing']],
      extn:[[0,'working'],[om('10:40'),'standing'],[om('10:52'),'exited']],
      scout:[[0,null],[om('12:44'),'starting'],[om('12:45'),'working']],
      uil:[[0,'idle'],[30,'working'],[90,'idle'],[om('12:55'),'working'],[om('13:01'),'idle']],
      orbd:[[0,'working'],[om('10:30'),'idle'],[om('12:58'),'working']],
      orbg:[[0,'working'],[om('10:40'),'standing'],[om('10:52'),'held']],
      spl:[[0,'idle'],[45,'working'],[120,'idle'],[om('12:45'),'working'],[om('13:00'),'idle']],
      list:[[0,'working'],[om('10:40'),'standing'],[om('10:52'),'exited'],[om('13:03'),'starting']],
      bazaar:[[0,'idle'],[om('11:05'),'working']],
      shop:[[0,'working'],[om('10:44'),'standing'],[om('10:52'),'exited']],
      rev:[[0,null],[om('12:47'),'starting'],[om('12:48'),'working'],[om('12:51'),'done']],
      rev2:[[0,null],[om('13:04'),'starting']],
      res:[[0,null],[om('12:50'),'starting'],[om('12:51'),'working']],
      pfl:[[0,'idle'],[om('12:56'),'working'],[om('12:58'),'idle']],
      auth:[[0,'working'],[om('10:50'),'idle'],[om('12:57'),'working']],
      file:[[0,'working'],[om('10:45'),'standing'],[om('10:52'),'exited'],[om('12:30'),'queued']],
      cfd:[[0,'idle'],[om('10:40'),'standing'],[om('10:52'),'exited']],
      pkg:[[0,'idle'],[om('10:41'),'standing'],[om('10:52'),'exited'],[om('12:20'),'unknown']],
      usr:[[0,'notstarted']],
      sales:[[0,'working'],[om('12:31'),'crashed']],
      party:[[0,'working'],[om('10:46'),'standing'],[om('10:52'),'exited']],
      e2e:[[0,'working'],[om('10:20'),'idle'],[om('12:53'),'working']],
      prn:[[0,null]], sc2:[[0,null]], rv3:[[0,null]], rs2:[[0,null]]
    }[a.id]||[[0,a.s]];
    return P.map(([f,s])=>[T8+f,s]);
  }
  // 30 days before today: office hours on weekdays, night runs for some builders, quiet weekends, a few failures and restarts, the 20 Oct pause.
  function histPlan(a){
    const ev=[];
    if(a.life){ const [s,e,g]=a.life; ev.push([-1e9,null]); if(a.throw){ ev.push([s,'starting'],[s+1,'working'],[e,'done'],[g,null]); return ev; } ev.push([-1e9,'exited']); }
    else if(a.throw) return [[-1e9,null]];
    if(a.id==='usr') return [[-1e9,'notstarted']];
    const kind = a.id==='orch'?'hub': a.id==='stew'?'steward': a.role==='lead'?'lead': a.id==='e2e'?'e2e':'builder';
    if(!a.life) ev.push([-1e9, kind==='hub'||kind==='steward'?'idle':'exited']);
    const end=a.life? a.life[1] : T8;
    for(let k=0;k<30;k++){
      const d0=TODAY0-(30-k)*DAY, wd=dateOf(d0+720).getDay(), weekend=wd===0||wd===6, R=rng(hash(a.id)+k*7919);
      const blocks=(from,to)=>{ let t=from; while(t<to){ ev.push([t, R()<.64?'working':'idle']); t+=18+Math.floor(R()*72); } };
      if(kind==='hub'||kind==='steward'){ if(!weekend){ blocks(d0+8*60+Math.floor(R()*20), d0+19*60); ev.push([d0+19*60+30,'idle']); } else if(R()<.6){ ev.push([d0+10*60,'working'],[d0+10*60+35,'idle']); } continue; }
      if(!weekend){
        const st=d0+8*60+Math.floor(R()*45); ev.push([st,'starting']); blocks(st+2, d0+18*60);
        if(R()<.05){ const c=st+90+Math.floor(R()*300); ev.push([c,'crashed'],[c+25+Math.floor(R()*80),'starting'],[c+115,'working']); }
        ev.push([d0+18*60+15,'standing'],[d0+18*60+24,'exited']);
        if(kind==='e2e'){ const n=d0+DAY+2*60; ev.push([n,'starting'],[n+2,'working'],[n+70,'standing'],[n+76,'exited']); }
        else if(kind==='builder' && R()<.35){ const n=d0+22*60; ev.push([n,'starting']); blocks(n+2,n+290); ev.push([n+295,'standing'],[n+302,'exited']); }
      } else if(kind==='builder' && R()<.15){ const n=d0+10*60; ev.push([n,'starting']); blocks(n+2,n+90); ev.push([n+95,'standing'],[n+100,'exited']); }
    }
    // the 20 Oct pause: everyone stands down at 15:00; the hub and the Steward stay up, idle
    const [ps]=PAUSES[0]; const keep=kind==='hub'||kind==='steward';
    let out=ev.filter(([t])=>t<ps || (t>=T8)); if(!a.life||end>ps){ out.push([ps, keep?'idle':'standing']); if(!keep) out.push([ps+8,'exited']); }
    out=out.filter(([t])=>t<end || (a.life&&t>=end)); if(a.life){ out=out.filter(([t])=>t<end); out.push([end,'standing'],[end+6,'exited'],[a.life[2],null]); }
    out.sort((p,q)=>p[0]-q[0]);
    return out.filter(([t])=>t<T8);
  }
  A.forEach(a=>{ const h=histPlan(a), t=todayPlan(a); const all=h.concat(t), plan=[]; all.forEach(([f,s])=>{ if(plan.length && plan[plan.length-1][0]===f) plan[plan.length-1][1]=s; else if(!plan.length||plan[plan.length-1][1]!==s) plan.push([f,s]); }); a.plan=plan; });
  function idxAt(a, m){ const P=a.plan; let lo=0,hi=P.length-1,r=-1; while(lo<=hi){ const mid=(lo+hi)>>1; if(P[mid][0]<=m){ r=mid; lo=mid+1; } else hi=mid-1; } return r; }
  function stateAt(a, m){ if(a.out) return 'idle'; const i=idxAt(a,m); const s=i<0?null:a.plan[i][1]; return s!==null && inGap(m)? 'unknown' : s; }
  function segStart(a, m){ const i=idxAt(a,m); return i<0?0:Math.max(0,a.plan[i][0]); }
  // context per minute, and the compactions it implies
  const HISTEV = [];
  A.forEach(a=>{ const H=new Uint16Array(NOWM+1), P=a.plan; let c=Math.round(a.lim*.2), j=0;
    for(let m=0;m<=NOWM;m++){ while(j+1<P.length && P[j+1][0]<=m) j++; const s=P[j][0]<=m?P[j][1]:null;
      if(s==='working'){ c+=(m%2)+(m%5===0?1:0); if(c>=a.lim*.92){ c=Math.round(a.lim*.25); if(m<T8) HISTEV.push({m,id:a.id,s:'compact',txt:`compacted at ${a.lim}k`}); } }
      else if(s==null||['exited','held','asleep','queued','done','crashed'].includes(s)) c=Math.round(a.lim*.15);
      H[m]=c; }
    a.hctx=H; });
  // 30 days of messages, rebuilt as skein would from both sides' transcripts
  const REPO=(a)=>a.n.toLowerCase().replace(/ (service|adapter)$/,'-$1').replace(/ /g,'-');
  function genMsgs(){
    const out=[], run=(id,m)=>{ const s=stateAt(byId[id],m); return s&&RUNNING.has(s); };
    const add=(m,f,to,s,x)=>{ if(m>0 && m<T8 && (isOut(f)||run(f,m))) out.push({m,t:mclock(m),f,to,s,x}); };
    const LEADS=[['invl','warehouse'],['uil','ui'],['spl','order-run'],['pfl','platform']];
    for(let k=0;k<30;k++){ const d0=TODAY0-(30-k)*DAY, wd=dateOf(d0+720).getDay(), weekend=wd===0||wd===6, R=rng(4242+k*131), at=(h,mi)=>d0+h*60+mi, n=()=>100+Math.floor(R()*180);
      if(weekend){ if(R()<.7) add(at(10,5+Math.floor(R()*20)),'orch','stew','weekend: nothing in flight, the night queue is empty'); continue; }
      LEADS.forEach(([l,team],i)=>{ add(at(8,20+i*3),'orch',l,`morning queue: ${team} #${n()} first, then #${n()}`);
        const mem=A.filter(a=>a.up===byId[l].n&&!a.throw&&!a.life); mem.forEach((b,j)=>{ if(R()<.7){ const tk=n(); add(at(8,35+j*4+i),l,b.id,`take ${REPO(b)}#${tk}`); if(R()<.8) add(at(11+Math.floor(R()*5),Math.floor(R()*59)),b.id,l, R()<.75?`#${tk} pushed, gates green`:`#${tk} blocked: needs a ruling on the contract`); } });
        add(at(17,10+i*4),l,'orch',`${team}: ${1+Math.floor(R()*3)} merged, ${Math.floor(R()*3)} in review`); });
      add(at(9,4),'e2e','orch', R()<.8?`night journeys green, ${26+Math.floor(R()*3)}/28`:`S0${1+Math.floor(R()*5)} red: teardown 409 on a referenced config`);
      if(R()<.7) add(at(16,Math.floor(R()*50)),'stew','orch','process note: a dispatch went out without a skein assign record');
      if(R()<.22){ const tm=['warehouse','order-run','platform'][Math.floor(R()*3)], bs=A.filter(a=>a.team===tm&&a.role!=='lead'&&!a.throw&&!a.life); if(bs.length>1){ const p=bs[Math.floor(R()*bs.length)], q=bs.find(x=>x!==p); add(at(13,Math.floor(R()*59)),p.id,q.id,`is ${REPO(q)}#${n()} deployed yet?`); } }
      if(k===29){ LEADS.forEach(([l],i)=>add(at(9,4+i),'orch',l,'pausing the fleet at 09:12 (ruling 791): stand down your agents')); }
      if(k===26){ add(at(15,12),'visitor','pfl','are you the one who owns the authz toolkit? I need a client id for visitor'); add(at(15,20),'pfl','visitor','yes: open a request on acme-authz-kit, not here. I am not your lead.'); }
    }
    return out;
  }
  MSG.forEach(m=>{ m.m=mm(m['t']); });
  if(PROJ==='northwind') [['invl'],['uil'],['spl'],['pfl']].forEach(([l],i)=>MSG.push({t:`08:0${i+1}`,f:'orch',to:l,s:'ruling 791 pause lifted: restart your queues',m:mm(`08:0${i+1}`)}));
  if(PROJ==='northwind') MSG.push({t:'11:48',f:'acmehub',to:'orch',s:'acme here: is claude:spare yours right now? it is at 93%',m:mm('11:48')},{t:'11:50',f:'orch',to:'acmehub',s:'two of ours are on it; they move at their next turn',m:mm('11:50')});
  if(PROJ==='northwind') MSG.push({t:'12:36',f:'visitor',to:'pfl',s:'visitor again: can you approve the client id today?',m:mm('12:36')},{t:'12:39',f:'pfl',to:'visitor',s:'no: ask the operator; this goes through the hub',m:mm('12:39')});
  MSG = (PROJ==='northwind'?genMsgs():[]).concat(MSG).filter(m=>m.m<=NOWM && !inGap(m.m)).sort((p,q)=>p.m-q.m);
  MSG.forEach(m=>{ m.out=isOut(m.f)||isOut(m.to); m.side=!m.out&&sideways(m); m.cost=byId[m.to].ctx||40; if(isToday(m.m)){ const k=`${m.t} ${m.f} ${m.to}`; if(FULL[k]) m.x=FULL[k]; if(PVSET[k]) m.pv=PVSET[k]; } });
  // MCP servers, subagents, background shells and workflows (example data)
  const R0 = rng(77);
  const workingMinutes=(a, from, to)=>{ const ms=[]; for(let m=from;m<=to;m+=7) if(stateAt(a,m)==='working') ms.push(m); return ms; };
  const MCPDEF = {orch:{github:['issue_read','pr_list','search_issues'],scape:['note_append']},invs:{github:['pr_create','checks_list'],oilbird:['scan','issues']},bazaar:{github:['issue_comment','checks_list']},auth:{github:['pr_list'],atlassian:['jira_search']},e2e:{oilbird:['quality_gate']},stew:{scape:['note_append','note_read']},spl:{github:['pr_list','pr_review']},orbd:{github:['pr_create']}};
  const MCP = {};
  Object.entries(MCPDEF).filter(([id])=>byId[id]&&PROJ==='northwind').forEach(([id,srv])=>{ const a=byId[id], ms=workingMinutes(a,NOWM-7*DAY,NOWM); MCP[id]={};
    Object.entries(srv).forEach(([name,tools],si)=>{ const calls=[]; ms.forEach(m=>{ if(R0()<.22) calls.push({m,tool:tools[Math.floor(R0()*tools.length)],err:R0()<.04}); }); MCP[id][name]=calls; }); });
  function mcpIn(id, from, to){ const s=MCP[id]; if(!s) return []; return Object.entries(s).map(([name,calls])=>{ const c=calls.filter(x=>x.m>from&&x.m<=to); if(!c.length) return null; const tools={}; c.forEach(x=>tools[x.tool]=(tools[x.tool]||0)+1); return {name,n:c.length,err:c.filter(x=>x.err).length,last:c[c.length-1].m,tools}; }).filter(Boolean).sort((p,q)=>q.n-p.n); }
  const SUBS = PROJ!=='northwind'? {} : {
    orch:[{type:'Explore',desc:'where the operator page cards are built',start:mm('12:58'),tok:'41k'},{type:'general-purpose',desc:'draft the C4 card text',start:mm('13:01'),tok:'18k'},{type:'sweeper',desc:'count open needs-ruling by version',start:mm('13:02'),tok:'6k'},{type:'Explore',desc:'the run logs from the night queue',start:mm('12:30'),end:mm('12:36'),tok:'52k'}],
    orbd:[{type:'test-runner',desc:'vitest, 7,720 tests, 3 workers',start:mm('12:59'),tok:'12k'},{type:'Explore',desc:'where the draft is saved',start:mm('12:40'),end:mm('12:44'),tok:'23k'},{type:'general-purpose',desc:'storybook a11y pass',start:mm('12:20'),end:mm('12:27'),tok:'31k',failed:true}]
  };
  const SHELLS = PROJ!=='northwind'? {} : {invs:[{cmd:'npm run test:integration -- --watch',kind:'shell',start:mm('12:44')},{cmd:'gh run watch 1187 (monitor)',kind:'monitor',start:mm('12:50')}]};
  const WF = PROJ!=='northwind'? {} : {e2e:[{name:'journey-suite S03, 28 journeys',start:mm('12:53'),step:'19 of 28'}]};
  // Annotations, as skein reads them: a rate limit with its reset, compacting now, a hook that fires nothing while the process lives, refusals by a guard.
  const ANN = PROJ!=='northwind'? {} : {
    bazaar:[{k:'rate',short:'limit',text:'rate-limited until 13:20 (claude:spare, 5-hour limit)',from:mm('12:58'),to:mm('13:20')}],
    orbd:[{k:'compact',short:'compact',text:'compacting now: summarising 362k of 400k',from:mm('13:03'),to:mm('13:06')}],
    auth:[{k:'hook',short:'hook',text:'hook not firing: no events for 6 min while the process is alive (pid 4711)',from:mm('12:58'),to:NOWM+60}],
    file:[{k:'guard',short:'refused',text:'start refused: memory guard (projected 16.9 of 18 GB, limit 85%)',from:mm('12:30'),to:NOWM+60}],
    list:[{k:'guard',short:'blocked',text:'push blocked: phase rule, the #206 deploy window is not open',from:mm('13:03'),to:NOWM+60}],
    labl:[{k:'guard',short:'blocked',text:'push blocked: phase paused (ruling 791)',from:TODAY0-DAY+9*60+20,to:TODAY0-DAY+9*60+40}]
  };
  const annAt=(id, m)=>(ANN[id]||[]).filter(x=>m>=x.from&&m<x.to);
  const subsAt=(id, m)=>(SUBS[id]||[]).filter(s=>s.start<=m && (s.end==null || s.end>m) && m<=NOWM);
  const shellsAt=(id, m)=>(SHELLS[id]||[]).filter(s=>s.start<=m);
  const wfAt=(id, m)=>(WF[id]||[]).filter(s=>s.start<=m);
  const present=(a)=> stateAt(a, hooks.past()?hooks.T():NOWM)!==null;
  const presentKey=()=>A.filter(present).map(a=>a.id).join();

  const MACHINE = {ramGB:18, cores:10, osGB:6.2, swapGB:0.8};
  const PORTS = {e2e:['5432 postgres (testcontainers)','3000 journey api'], invs:['54329 postgres (testcontainers)'], orbd:['6006 storybook']};
  const ROLEOF=(a)=> a.throw? 'throwaway' : a.role==='lead'? 'lead' : (a.role==='hub'||a.role==='oversight')? 'hub' : 'service';
  function resAt(a, m){ if(!a||a.out) return {cpu:0,mem:0,procs:[],n:0}; const s=stateAt(a,m); if(s==='unknown') return {cpu:null,mem:null,procs:[],n:null,unread:true}; if(!s||!RUNNING.has(s)) return {cpu:0,mem:0,procs:[],n:0};
    const R=rng(hash(a.id)+Math.floor(m/5)), work=s==='working', base=a.role==='hub'?150:a.role==='lead'?120:a.throw?70:110, subs=subsAt(a.id,m).length+wfAt(a.id,m).length;
    const claude={name:'claude',kind:'claude',mem:Math.round((work? base+70+R()*150 : 40+R()*150*(base/150))+subs*45),cpu:+(work? 6+R()*38+subs*6 : R()*2).toFixed(1)};
    const mcps=Object.keys(MCPDEF[a.id]||{}).map(n=>({name:`${n} MCP server`,kind:'mcp',mem:Math.round(30+hash(a.id+n)%90),cpu:+(work? R()*3 : .1).toFixed(1)}));
    const shells=shellsAt(a.id,m).map(x=>{ const heavy=/test/.test(x.cmd), spike=heavy&&Math.floor(m/6)%3===0; return {name:x.cmd,kind:x.kind,mem:Math.round(heavy?(spike?1100+R()*900:320+R()*180):22+R()*18),cpu:+(heavy?(spike?120+R()*40:18+R()*20):R()*2).toFixed(1),children:heavy?4:0}; });
    const procs=[claude,...mcps,...shells]; return {cpu:+procs.reduce((t,p)=>t+p.cpu,0).toFixed(1), mem:procs.reduce((t,p)=>t+p.mem,0), procs, n:procs.reduce((t,p)=>t+1+(p.children||0),0)}; }
  const resSeries=(a, from, to, n)=>Array.from({length:n},(_,i)=>resAt(a,Math.round(from+(to-from)*i/(n-1))));
  const diskMB=(a)=> a.out? 0 : (hash(a.id)%900)+(a.role==='builder'?400:60);
  const netKB=(a, m)=>{ const s=stateAt(a,m); return s==='working'? 20+hash(a.id+Math.floor(m/5))%180 : 0; };
  const fmtMB=(mb)=> mb>=1024? `${(mb/1024).toFixed(1)} GB` : `${Math.round(mb)} MB`;
  const p95=(v)=>{ if(!v.length) return 0; const s=v.slice().sort((p,q)=>p-q); return s[Math.min(s.length-1,Math.floor(s.length*.95))]; };
  // per role: average and p95 footprint over the window, from the samples where the agent was up
  function roleStats(){ const end=liveEnd(), from=Math.max(0,end-W()), out={hub:[],lead:[],service:[],throwaway:[]};
    A.forEach(a=>{ if(a.out) return; resSeries(a,from,end,24).forEach(r=>{ if(r.mem) out[ROLEOF(a)].push(r.mem); }); });
    const st={}; Object.entries(out).forEach(([k,v])=>{ st[k]={avg:v.length? v.reduce((s,x)=>s+x,0)/v.length : 0, p95:p95(v), n:v.length}; }); return st; }
  function projectRes(){ const end=liveEnd(), from=Math.max(0,end-W()), n=24; const tot=Array(n).fill(0), cpu=Array(n).fill(0), byRole={hub:0,lead:0,service:0,throwaway:0};
    A.forEach(a=>{ if(a.out) return; resSeries(a,from,end,n).forEach((r,i)=>{ tot[i]+=r.mem; cpu[i]+=r.cpu; }); byRole[ROLEOF(a)]+=resAt(a,end).mem; });
    return {mem:tot[n-1], memPeak:Math.max(...tot), cpu:cpu[n-1], cpuPeak:Math.max(...cpu), memSeries:tot, cpuSeries:cpu, byRole}; }
  function mcpDup(){ const end=liveEnd(), by={}; A.forEach(a=>{ resAt(a,end).procs.filter(p=>p.kind==='mcp').forEach(p=>{ const n=p.name.replace(' MCP server',''); (by[n]=by[n]||{n,count:0,mb:0,max:0}); by[n].count++; by[n].mb+=p.mem; by[n].max=Math.max(by[n].max,p.mem); }); });
    return Object.values(by).filter(x=>x.count>1).map(x=>({...x, save:x.mb-x.max})).sort((p,q)=>q.save-p.save); }
  const sparkPts=(v)=>{ const m=Math.max(6,...v); return v.map((x,i)=>`${(i*(80/(v.length-1))).toFixed(1)},${(18-x/m*16).toFixed(1)}`).join(' '); };
  function projects(){ if(Q.get('projects')==='none') return [];
    const dp = PROJ==='northwind' ? (()=>{ const vis=A.filter(a=>hooks.visible(a.id)), run=vis.filter(a=>RUNNING.has(a.s)).length, work=vis.filter(a=>a.s==='working').length, pr=projectRes(); return {id:'northwind',phase:phaseAt(NOWM),total:vis.length,run,work,needs:vis.filter(a=>a.s==='waiting').length,failed:vis.filter(a=>a.s==='crashed').length,spark:Array.from({length:30},(_,i)=>A.reduce((s,a)=>s+(a.hist[i]||0),0)),tokens:A.reduce((s,a)=>s+a.w,0),last:Math.max(...MSG.filter(m=>Number.isFinite(m.m)).map(m=>m.m)),acct:'claude:work',mem:pr.mem,memP95:p95(pr.memSeries),cpu:pr.cpu,live:true}; })()
      : {id:'northwind',phase:'building',total:25,run:16,work:7,needs:1,failed:1,spark:Array.from({length:30},(_,i)=>18+Math.round(6*Math.sin(i/3))),tokens:6.2,last:NOWM,acct:'claude:work',mem:5600,memP95:7400,cpu:180};
    return [dp,
      {id:'acme',phase:'paused',total:3,run:3,work:0,needs:0,failed:0,spark:Array(30).fill(0),tokens:.4,last:mm('09:12'),acct:'claude:team',mem:330,memP95:410,cpu:1.2},
      {id:'wagtail',phase:'building',total:2,run:1,work:1,needs:0,failed:0,spark:Array.from({length:30},(_,i)=>2+(i%4)),tokens:2.1,last:mm('13:01'),acct:'claude:spare',mem:620,memP95:1900,cpu:22}]
      .sort((p,q)=> (q.needs+q.failed)-(p.needs+p.failed) || q.last-p.last); }
  const MACHINE_TOML = `[[target]]\nid = "mini64"\nname = "Mac mini, M4 Pro, 64 GB"\nram_gb = 64\n\n[[target]]\nid = "mini32"\nname = "Mac mini, M4, 32 GB"\nram_gb = 32\n\n[[target]]\nid = "mini24"\nname = "Mac mini, M4, 24 GB"\nram_gb = 24`;
  const PROFILES = (()=>{ const out=[]; MACHINE_TOML.split('[[target]]').slice(1).forEach(b=>{ const g=k=>(b.match(new RegExp(k+'\\s*=\\s*"?([^"\\n]+)"?'))||[])[1]; out.push([g('id'),g('name'),+g('ram_gb')]); }); out.push(['custom','Custom size',null]); return out; })();
  const NEXT = [['orch','auth','#65: E2E S04 next, hold the deploy'],['invs','invl','#215 pushed, gates green 412/412'],['scout','invs','port wait is 10 s, fixed: raise it in the compose file'],['bazaar','spl','#217 evidence posted'],['e2e','orch','S04 green, 28/28'],['orbd','uil','#162 photos flow ready for the Designer'],['auth','pfl','#65 actor check in, gates green']];
  let tick = 0;
  function live(){
    const told=[]; if(hooks.past()) return told;
    tick++; A.forEach(a=>{ const x=hooks.xOf(a.id); if(x!=null) a.x=x; }); now.setSeconds(now.getSeconds()+20);
    A.forEach(a=>{
      if(a.s==='idle'||a.s==='waiting'){ if(tick%3===0) a.since++; a.hist.push(0); a.hist.shift(); return; }
      if(a.s!=='working') return;
      const turns=Math.max(0,Math.round(3+3*Math.sin(tick/2+a.x)+Math.random()*2)); a.hist.push(turns); a.hist.shift();
      a.w+=turns*0.0016; a.rr+=turns*a.ctx/1000*0.9; a.ctx=Math.min(a.lim,a.ctx+Math.round(turns*0.6));
      if(a.ctx>=a.lim*0.97){ a.ctx=Math.round(a.lim*0.27); a.cmp++; a.log.unshift({t:clock(),tool:'compact',d:`summarised at ${a.lim}k, re-briefed by the session brief`,fresh:true}); LIVEEV.push({m:mm(clock()),id:a.id,s:'compact',txt:`compacted at ${a.lim}k`}); }
      const st=STEPS[a.id]; if(st&&Math.random()<.35){ const s=st[Math.floor(Math.random()*st.length)]; a.step=s; a.stepSince=0; a.log.unshift({t:clock(),tool:s[0],d:s[1],fresh:true}); a.log=a.log.slice(0,12); } else if(a.step) a.stepSince++;
    });
    if(PROJ==='northwind' && tick%3===0){ const [f,to,s]=NEXT[(tick/3)%NEXT.length|0]; const m={t:clock(),m:mm(clock()),f,to,s}; m.side=sideways(m); m.out=false; m.cost=byId[to].ctx||40; MSG.push(m); told.push(`${byId[f].n} → ${byId[to].n}: ${s}`); }
    if(PROJ==='northwind' && tick===5){ const l=byId.list; l.s='working'; l.beat=1.2; if(STEPS[l.id]&&!l.step){ l.step=STEPS[l.id][0]; l.stepSince=0; } LIVEEV.push({m:mm(clock()),id:'list',s:'working'}); told.push('Listing Service is working now'); }
    if(PROJ==='northwind' && tick===8){ const l=byId.labl; l.s='exited'; l.at=clock(); l.nowline='NOW (Label Service): #241 · merged · last gate GATES_FULL 412/412 exit 0 · open: none'; LIVEEV.push({m:mm(clock()),id:'labl',s:'exited'}); told.push('Label Service stood down and exited, its NOW line is on main'); }
    return told;
  }
  const pvOf=(m)=>{ if(m.pv) return m.pv; if(isOut(m.to)) return 'sent'; if(isOut(m.f)) return 'received'; const s=stateAt(byId[m.to],m.m); return s&&RUNNING.has(s)?'both':'sent'; };
  return { ST, ORDER, RUNNING, A, OUT, byId, byName, LANES, PROJ, HOME, ACCTS, STEPS, MSG, ASG, CARD, OWNS, now, clock, DAY, NOWM, NOWDATE, TODAY0, T8,
    mclock, mm, dayStart, PAUSES, GAPS, inGap, phaseAt, stateAt, segStart, idxAt, HISTEV, LIVEEV, MCPDEF, mcpIn, SUBS, SHELLS, WF, ANN, annAt, subsAt, shellsAt, wfAt,
    MACHINE, PORTS, ROLEOF, resAt, resSeries, diskMB, netKB, p95, roleStats, projectRes, mcpDup, projects, PROFILES, isOut, sideways, pvOf, hash, live };
}
