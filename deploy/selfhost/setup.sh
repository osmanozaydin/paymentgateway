#!/bin/sh
# .env dosyasını .env.example'dan oluşturur ve tüm sırları güvenli rastgele değerlerle doldurur.
# Var olan bir .env'ye dokunmaz.
set -eu
cd "$(dirname "$0")"

if [ -f .env ]; then
  echo ".env zaten var; değiştirilmedi." >&2
  exit 1
fi
command -v openssl >/dev/null 2>&1 || { echo "openssl gerekli" >&2; exit 1; }

printf "Alan adı (ör. odeme.ornek.com): "; read -r domain
printf "Let's Encrypt e-postası: "; read -r acme
printf "İlk yönetici e-postası: "; read -r admin

hex() { openssl rand -hex "$1"; }
b64() { openssl rand -base64 "$1" | tr -d '\n'; }
pass() { openssl rand -base64 24 | tr -d '\n/+=' | cut -c1-20; }

sed \
  -e "s|^DOMAIN=.*|DOMAIN=${domain}|" \
  -e "s|^ACME_EMAIL=.*|ACME_EMAIL=${acme}|" \
  -e "s|^ADMIN_EMAIL=.*|ADMIN_EMAIL=${admin}|" \
  -e "s|^ADMIN_PASSWORD=.*|ADMIN_PASSWORD=$(pass)Aa1!|" \
  -e "s|^PG_PASSWORD=.*|PG_PASSWORD=$(hex 24)|" \
  -e "s|^PGW_MASTER_KEYS=.*|PGW_MASTER_KEYS=1:$(hex 32)|" \
  -e "s|^CONSOLE_PANEL_SECRET=.*|CONSOLE_PANEL_SECRET=$(hex 32)|" \
  -e "s|^CONSOLE_ADMIN_SECRET=.*|CONSOLE_ADMIN_SECRET=$(hex 32)|" \
  -e "s|^SESSION_SECRET=.*|SESSION_SECRET=$(b64 48)|" \
  .env.example > .env
chmod 600 .env
mkdir -p backups

echo
echo ".env oluşturuldu. İlk yönetici parolası .env içindeki ADMIN_PASSWORD satırındadır."
echo "DNS: sso, api, pay, panel, admin alt alanları bu sunucuyu göstermeli."
echo "Başlatmak için: docker compose up -d"
echo "Yönetim: https://admin.${domain}   Üye işyeri paneli: https://panel.${domain}"
