/*!
 * PaymentGateway.com.tr gömülü ödeme formu SDK'sı.
 * Kart bilgisi bu sayfaya hiç uğramaz: bir <iframe> içinde pay.paymentgateway.com.tr'nin kendi formu açılır.
 * Kullanım: https://paymentgateway.com.tr/docs/js-sdk
 */
(function (global) {
  "use strict";

  function embed(opts) {
    opts = opts || {};
    var container = typeof opts.container === "string" ? document.querySelector(opts.container) : opts.container;
    if (!container) {
      throw new Error("PGW.embed: container bulunamadı");
    }
    if (!opts.url) {
      throw new Error("PGW.embed: url (checkout oturumu adresi, embed:true ile oluşturulmalı) zorunlu");
    }

    var iframe = document.createElement("iframe");
    iframe.src = opts.url;
    iframe.style.width = "100%";
    iframe.style.border = "0";
    iframe.style.minHeight = (opts.minHeight || 420) + "px";
    iframe.style.transition = "height .15s ease";
    iframe.setAttribute("title", "Güvenli ödeme");
    iframe.setAttribute("allow", "payment");
    container.innerHTML = "";
    container.appendChild(iframe);

    var done = false;
    function onMessage(e) {
      if (!e.data || e.data.source !== "pgw" || e.source !== iframe.contentWindow) {
        return;
      }
      switch (e.data.type) {
        case "resize":
          if (e.data.height) {
            iframe.style.height = e.data.height + "px";
          }
          break;
        case "declined":
          if (opts.onDeclined) {
            opts.onDeclined(e.data);
          }
          break;
        case "result":
          if (done) {
            return; // aynı sonuç birden fazla postMessage ile gelmez, ama savunma amaçlı
          }
          done = true;
          if (e.data.status === "captured" || e.data.status === "authorized") {
            if (opts.onSuccess) {
              opts.onSuccess(e.data);
            }
          } else if (e.data.status === "pending") {
            if (opts.onPending) {
              opts.onPending(e.data);
            }
          } else if (opts.onDeclined) {
            opts.onDeclined(e.data);
          }
          break;
      }
    }
    global.addEventListener("message", onMessage);

    return {
      iframe: iframe,
      destroy: function () {
        global.removeEventListener("message", onMessage);
        if (iframe.parentNode) {
          iframe.parentNode.removeChild(iframe);
        }
      },
    };
  }

  global.PGW = { embed: embed };
})(window);
