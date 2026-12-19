set -e
mkdir -p /export/docs /run/ganesha
sync_seed() {
  if [ -d /seed ]; then
    cp -ru /seed/. /export/docs/
    chmod -R a+rX /export/docs
  fi
}
sync_seed
( while sleep "${SEED_SYNC_SECONDS:-20}"; do sync_seed; done ) &
exec ganesha.nfsd -F -L /dev/stdout -f /etc/ganesha/ganesha.conf -N NIV_EVENT
