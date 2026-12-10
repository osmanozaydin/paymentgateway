// Package all, tüm sağlayıcı paketlerini içe aktararak kayıt defterine eklenmelerini sağlar.
// Yeni bir sağlayıcı paketi eklendiğinde buraya bir blank import eklenir.
package all

import (
	_ "paymentgateway/internal/vpos/providers/adyen"
	_ "paymentgateway/internal/vpos/providers/akbank"
	_ "paymentgateway/internal/vpos/providers/albaraka"
	_ "paymentgateway/internal/vpos/providers/boa"
	_ "paymentgateway/internal/vpos/providers/garanti"
	_ "paymentgateway/internal/vpos/providers/halkode"
	_ "paymentgateway/internal/vpos/providers/intervpos"
	_ "paymentgateway/internal/vpos/providers/iyzico"
	_ "paymentgateway/internal/vpos/providers/lidio"
	_ "paymentgateway/internal/vpos/providers/moka"
	_ "paymentgateway/internal/vpos/providers/nestpay"
	_ "paymentgateway/internal/vpos/providers/odeal"
	_ "paymentgateway/internal/vpos/providers/param"
	_ "paymentgateway/internal/vpos/providers/paratika"
	_ "paymentgateway/internal/vpos/providers/payflex"
	_ "paymentgateway/internal/vpos/providers/payfor"
	_ "paymentgateway/internal/vpos/providers/paynet"
	_ "paymentgateway/internal/vpos/providers/paytr"
	_ "paymentgateway/internal/vpos/providers/posnet"
	_ "paymentgateway/internal/vpos/providers/stripe"
	_ "paymentgateway/internal/vpos/providers/tami"
	_ "paymentgateway/internal/vpos/providers/tosla"
	_ "paymentgateway/internal/vpos/providers/vakifbank"
)
