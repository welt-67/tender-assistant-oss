set -e
user="${SMB_USER:-tender}"
id "$user" >/dev/null 2>&1 || useradd -M -s /usr/sbin/nologin "$user"
printf '%s\n%s\n' "${SMB_PASSWORD:-tender}" "${SMB_PASSWORD:-tender}" | smbpasswd -s -a "$user" >/dev/null
mkdir -p /run/samba
exec smbd --foreground --no-process-group --debug-stdout
