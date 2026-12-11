"""E-ticaret eklentilerinin indirilebilir zip paketlerini üretir: python tools/build-plugins.py

Çıktı: apps/site/public/downloads/. Zaman damgası sabitlenir (aynı kaynak → aynı zip).
"""
import os
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "apps", "site", "public", "downloads")
STAMP = (2026, 1, 1, 0, 0, 0)

# (zip adı, kaynak klasör, zip içindeki kök)
PACKAGES = [
    ("payment-gateway-tr-woocommerce.zip", "integrations/woocommerce/payment-gateway-tr", "payment-gateway-tr"),
    # OpenCart 4: dosya adı uzantı koduyla aynı olmalı (pgw.ocmod.zip), içerik kökte durur.
    ("pgw.ocmod.zip", "integrations/opencart/pgw", ""),
    ("payment-gateway-tr-prestashop.zip", "integrations/prestashop/pgw", "pgw"),
    ("payment-gateway-tr-magento2.zip", "integrations/magento/PaymentGatewayTr/Pgw", "app/code/PaymentGatewayTr/Pgw"),
]


def build(name, src, prefix):
    src = os.path.join(ROOT, src)
    files = []
    for d, _, fs in os.walk(src):
        for f in fs:
            files.append(os.path.join(d, f))
    files.sort()
    path = os.path.join(OUT, name)
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        for f in files:
            rel = os.path.relpath(f, src).replace(os.sep, "/")
            arc = (prefix + "/" + rel) if prefix else rel
            info = zipfile.ZipInfo(arc, STAMP)
            info.compress_type = zipfile.ZIP_DEFLATED
            info.external_attr = 0o644 << 16
            with open(f, "rb") as fh:
                z.writestr(info, fh.read())
    print("%-40s %3d dosya  %6d bayt" % (name, len(files), os.path.getsize(path)))


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    for p in PACKAGES:
        build(*p)
