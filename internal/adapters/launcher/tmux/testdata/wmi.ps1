# Starts the test binary $exe again through WMI, whose process is no child of this one and so sits in
# none of its jobs, running the one test $name. Its output goes to $log, and $done appears when it ends.
param($exe, $name, $log, $done)
$line = 'cmd /s /c "set TMUX_TEST_OUTSIDE=1&& "{0}" -test.run=^{1}$ -test.v > "{2}" 2>&1 & echo done> "{3}""' -f $exe, $name, $log, $done
$made = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $line; CurrentDirectory = (Get-Location).Path }
exit $made.ReturnValue
