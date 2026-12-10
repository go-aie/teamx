#!/bin/sh
# Isolated R4.2 acceptance only. Installed in the protected candidate release;
# the original Scion executable and arguments follow this launcher's argv.
printf 'R42_SLOW_CLONE_READY\n'
sleep 25
exec "$@"
