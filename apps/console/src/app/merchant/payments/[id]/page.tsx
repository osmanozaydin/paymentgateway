import { PaymentDetail } from "@/components/views/payments-view";
export const metadata = { title: "İşlem Detayı" };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <PaymentDetail id={id} />;
}