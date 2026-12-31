No release has the fault: up to v0.7.1 the Engine wrote to the database itself, and only the message to skein-database, new in v0.8.0, had a limit an event of a megabyte went past.
