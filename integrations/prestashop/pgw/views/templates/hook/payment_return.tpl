{if $pgw_paid}
  <p>Ödemeniz alındı. Sipariş referansınız: <strong>{$pgw_reference|escape:'html':'UTF-8'}</strong>.</p>
{else}
  <p>Ödemeniz doğrulanıyor. Onaylandığında siparişiniz otomatik güncellenecek ve size e-posta gönderilecektir. Sipariş referansınız: <strong>{$pgw_reference|escape:'html':'UTF-8'}</strong>.</p>
{/if}
