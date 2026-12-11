define(['Magento_Checkout/js/view/payment/default', 'mage/url'], function (Component, url) {
    'use strict';
    return Component.extend({
        defaults: { template: 'PaymentGatewayTr_Pgw/payment/pgw' },
        redirectAfterPlaceOrder: false,
        afterPlaceOrder: function () {
            window.location.replace(url.build('pgw/checkout/redirect'));
        }
    });
});
