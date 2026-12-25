#!/bin/sh
set -eu
cd "$(dirname "$0")/app/src/main/java/com/nickbevers/iglogames"
# Reject logging in any package that handles credentials.
if grep -rEl 'android\.util\.Log|(^|[^[:alnum:]_])Log[[:space:]]*\.' api launch secure setup tls; then
    exit 1
else
    test "$?" -eq 1
fi
