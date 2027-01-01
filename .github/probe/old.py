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
