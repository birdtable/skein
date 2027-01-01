# Patches the runtime of the Go copy at $1 to count what madvise answers, and to try a refusal again up to $2 times.
import sys
tries=int(sys.argv[2]); g=sys.argv[1]+"/src/runtime/"
def put(name,pairs):
    s=open(g+name).read()
    for a,b in pairs:
        assert s.count(a)==1,(name,a); s=s.replace(a,b)
    open(g+name,"w").write(s)
put("sys_darwin.go",[("""func madvise(addr unsafe.Pointer, n uintptr, flags int32) {
	libcCall(unsafe.Pointer(abi.FuncPCABI0(madvise_trampoline)), unsafe.Pointer(&addr))
""",f"""func madvise(addr unsafe.Pointer, n uintptr, flags int32) {{
	r := libcCall(unsafe.Pointer(abi.FuncPCABI0(madvise_trampoline)), unsafe.Pointer(&addr))
	k := 0
	if flags == _MADV_FREE_REUSE {{
		k = 1
	}}
	ProbeMadvise[k][0]++
	ProbeMadvise[k][1] += uint64(n)
	if r != 0 {{
		ProbeMadvise[k][2]++
		ProbeMadvise[k][3] += uint64(n)
		ProbeMadvise[k][4] = uint64(-r)
		for i := 0; i < {tries} && r != 0; i++ {{
			r = libcCall(unsafe.Pointer(abi.FuncPCABI0(madvise_trampoline)), unsafe.Pointer(&addr))
		}}
		if r != 0 {{
			ProbeMadvise[k][5] += uint64(n)
		}}
	}}
"""),("func madvise_trampoline()\n","""func madvise_trampoline()

// ProbeMadvise is, for REUSABLE then REUSE: calls, bytes, refused calls,
// refused bytes, the last refusal's errno, bytes still refused after the retries.
var ProbeMadvise [2][6]uint64
""")])
put("sys_darwin_arm64.s",[("	BL	libc_madvise(SB)\n	RET\n","""	BL	libc_madvise(SB)
	MOVD	$-1, R1
	CMP	R0, R1
	BNE	noerr
	BL	libc_error(SB)
	MOVW	(R0), R0
	NEG	R0, R0
noerr:
	RET
""")])
