# Removes the folder that skein's packages had at /usr/bin/skein-hook up to v0.8.1, with skein in it. It
# runs before rpm unpacks; rpm stops halfway where a package has a program and the disk a folder.
if [ -d /usr/bin/skein-hook ]; then
	rm -f /usr/bin/skein-hook/skein
	rmdir /usr/bin/skein-hook
fi
