# v0.7.0's silentbudget_test.go given what the started case needs of it
import sys
p=sys.argv[1]+'/internal/tooling/acceptance/silentbudget_test.go'
s=open(p).read()
def r(a,b,n=1):
    global s
    assert s.count(a)>=1,a
    s=s.replace(a,b) if n==0 else s.replace(a,b,n)
r('const silentAgents = 9\n','''const silentAgents = 9

const quietSetup = 20 * time.Minute

func builders(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("builder-%d", i+1)
	}
	return names
}
''')
r('quietFleet(t, installedEngine(t, nil))','quietFleet(t, installedEngine(t, nil), silentAgents, nil)')
r('quietFleet(t, plantedEngine(t))','quietFleet(t, plantedEngine(t), silentAgents, nil)')
r('type quietMachine struct {\n','type quietMachine struct {\n	dir     string\n	env     map[string]string\n	end     func()\n')
r('func quietFleet(t *testing.T, engineProgram string) quietMachine {','func quietFleet(t *testing.T, engineProgram string, size int, fill func(context.Context, map[string]string)) quietMachine {')
a,b=s.split('func quietFleet(',1)[0],s[s.index('func quietFleet('):]
b=b.replace('i <= silentAgents','i <= size').replace('\\n", silentAgents)','\\n", size)').replace('started", silentAgents)','started", size)')
b=b.replace('t.Context(), 10*time.Minute)','t.Context(), quietSetup)',1)
b=b.replace('	first, err := rows(ctx)\n','	if fill != nil {\n		fill(ctx, env)\n	}\n	first, err := rows(ctx)\n',1)
b=b.replace('hook.Plugin(filepath.Join(dir, "skein"))','hook.Plugin(filepath.Join(filepath.Dir(engineProgram), "skein"))')
b=b.replace('return quietMachine{','end := func() {\n		if r := engine.Stop(); r.Code != 0 {\n			t.Fatalf("the Engine\'s stop: code %d:\\n%s", r.Code, r.Stdout)\n		}\n	}\n	return quietMachine{dir: dir, env: env, end: end, ')
s=s[:s.index('func quietFleet(')]+b
open(p,'w').write(s)
p=sys.argv[1]+'/internal/tooling/acceptance/startedbudget_test.go'
s=open(p).read()
r('programs := []string{"engine", "database"}','programs := []string{"engine"}')
open(p,'w').write(s)
p=sys.argv[1]+'/internal/tooling/perf/started.go'
s=open(p).read()
s=s.replace('noTime','"the window took no time"')
open(p,'w').write(s)

# and the release's own start and hooks, as the newer trees' harness has them
import re
p=sys.argv[1]+'/internal/tooling/acceptance/startedbudget_test.go'
s=open(p).read()
r('map[*clitest.HookRun]*wait','map[*clitest.HookRun]*besideWait',0)
r('type wait struct','type besideWait struct')
r('&wait{','&besideWait{',0)
open(p,'w').write(s)
new=open(sys.argv[2]+'/internal/tooling/acceptance/silentbudget_test.go').read()
started=re.search(r'\n// startedHooks is .*?\n}\n',new,re.S).group(0)
p=sys.argv[1]+'/internal/tooling/acceptance/silentbudget_test.go'
s=open(p).read()
r('	hooks   []byte\n','	skein   string\n	hooks   []byte\n')
r('	dir, env, run := unkeptFleetMachine(t)\n','	release := filepath.Dir(engineProgram)\n	testkit.Build("cmd/skein-hook").Install(t, release, "skein-hook")\n	skein := filepath.Join(release, "skein")\n	dir, env, run := unkeptFleetMachine(t)\n')
r('if r := run("fleet", "start"); r.Code','if r := clitest.RunAt(t, skein, dir, env, "fleet", "start"); r.Code')
s,n=re.subn(r'plugin, err := runtimeclaude\.HooksJSON\(.*?\n	}\n','plugin := startedHooks(t, env)\n',s,count=1,flags=re.S)
assert n==1
r('return quietMachine{dir: dir,','return quietMachine{skein: skein, dir: dir,')
r('	runtimeclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"\n','')
r('	"github.com/birdtable/skein/internal/hook"\n','')
if '\n	"slices"\n' not in s: r('	"strings"\n','	"slices"\n	"strings"\n')
open(p,'w').write(s+started)
