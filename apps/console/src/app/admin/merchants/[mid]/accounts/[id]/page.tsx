import { AccountDetail } from "@/components/views/accounts-view";
export default async function Page({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<{ tab?: string }> }) {
  const { id } = await params;
  const { tab } = await searchParams;
  return <AccountDetail id={id} initialTab={tab} />;
}