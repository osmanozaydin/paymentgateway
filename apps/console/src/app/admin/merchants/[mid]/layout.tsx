import { MerchantFrame } from "@/components/views/admin-views";
export default async function Layout({ children, params }: { children: React.ReactNode; params: Promise<{ mid: string }> }) {
  const { mid } = await params;
  return <MerchantFrame mid={mid}>{children}</MerchantFrame>;
}