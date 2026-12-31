# The update from v0.7.1's real archive to this tree's and back, on a throwaway Mac, with the login item skein itself writes.
set -u
new=$(ls "$PWD"/dist/*darwin_arm64.tar.gz); mkdir -p out dl; out=$PWD/out
gh release download v0.7.1 -R birdtable/skein -p '*darwin_arm64.tar.gz' -O dl/old.tgz || exit 1
bin=$HOME/.local/bin; mkdir -p "$bin"; export PATH="$bin:$PATH"; items=$HOME/Library/LaunchAgents; mkdir -p "$items"
put() { tar -xzf "$1" -C "$bin" --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'; echo "tar: $?"; }
look() { echo; echo "=== $1"; ls -l "$bin" | sed 1d | awk '{print $1,$9,$10,$11,$12}'
  ps -axo pid=,ucomm=,args= | grep -E 'skein|Skein' | grep -vE 'grep|upgrade.sh|goreleaser'; ls "$items" | grep skein
  plutil -extract ProgramArguments xml1 -o - "$items/dev.skein.engine.plist" 2>&1 | grep string
  launchctl print "gui/$(id -u)/dev.skein.engine" 2>&1 | grep -E '^\s(state|program|pid|last exit code|runs) ' ; skein version; skein engine 2>&1 | head -12; }
run() { echo; echo "\$ $*"; "$@" 2>&1; echo "exit $?"; }
put dl/old.tgz; run skein engine enable; run skein engine start; sleep 3
printf '<?xml version="1.0" encoding="UTF-8"?>\n<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">\n<plist version="1.0"><dict><key>Label</key><string>dev.skein.view</string><key>ProgramArguments</key><array><string>%s/skein</string><string>view</string><string>--all</string></array><key>RunAtLoad</key><true/></dict></plist>\n' "$bin" > "$items/dev.skein.view.plist"
launchctl bootstrap "gui/$(id -u)" "$items/dev.skein.view.plist"
look "v0.7.1 runs, with the dead view item"
mv "$bin/skein-engine" dl/kept; ln -s skein-app/nothing "$bin/skein-engine"; sleep 12; look "a link that leads nowhere in the Engine's place, 12 s"
rm "$bin/skein-engine"; mv dl/kept "$bin/skein-engine"; sleep 5
put "$new"; sleep 25; look "the new archive over it, nothing typed, 25 s"
run skein engine restart --dry-run; run skein engine restart; sleep 3; look "after skein engine restart"
put "$new"; sleep 25; look "the same archive again, nothing typed, 25 s"
screencapture -x out/notice.png; sudo sfltool dumpbtm > out/btm.txt 2>&1; grep -B6 -A12 'dev.skein' out/btm.txt | head -80
open "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"; sleep 12; screencapture -x out/login-items.png
osascript -e 'tell application "System Settings" to quit'; open -a "Activity Monitor"; sleep 10; screencapture -x out/activity.png
run skein engine stop --back-to v0.7.1; look "on the way back, before the old programs"
put dl/old.tgz; run skein engine start; sleep 3; look "v0.7.1 again"
put "$new"; run skein engine restart; sleep 3; look "and the new one again"
run skein doctor
