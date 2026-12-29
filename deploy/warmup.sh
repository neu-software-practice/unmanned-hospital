#!/bin/sh
set -eu
exec wget -qO- --post-data= --header="Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8090/admin/cache/warmup
