import { MerchantOverview } from "@/components/views/admin-views";
export default async function Page({ params }: { params: Promise<{ mid: string }> }) {
  const { mid } = await params;
  return <MerchantOverview mid={mid} />;
}