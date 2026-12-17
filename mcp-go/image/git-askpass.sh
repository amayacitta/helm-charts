#!/bin/sh
# Release the token only to hosts listed in GIT_ALLOWED_HOSTS (comma separated).
host=$(printf '%s' "$1" | sed -n "s#.*https://\([^@/']*@\)\{0,1\}\([^/':]*\).*#\2#p" | tr 'A-Z' 'a-z')
case ",$GIT_ALLOWED_HOSTS," in
  *",$host,"*) ;;
  *) exit 1 ;;
esac
case "$1" in
  Username*) echo "${GIT_USERNAME:-x-access-token}" ;;
  *) echo "$GIT_TOKEN" ;;
esac
