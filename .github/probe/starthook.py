# Patches os.StartProcess of the Go copy at $1 to ask os.ProbeStart first, so a probe sees every
# program this process starts, whichever library starts it, just before the fork.
import sys
p=sys.argv[1]+"/src/os/exec.go"
s=open(p).read()
a="""	testlog.Open(name)
	return startProcess(name, argv, attr)
"""
assert s.count(a)==1
s=s.replace(a,"""	testlog.Open(name)
	if ProbeStart != nil {
		if err := ProbeStart(name, argv); err != nil {
			return nil, &PathError{Op: "fork/exec", Path: name, Err: err}
		}
	}
	return startProcess(name, argv, attr)
""")+"""
// ProbeStart is asked before each start of a program.
var ProbeStart func(name string, argv []string) error
"""
open(p,"w").write(s)
