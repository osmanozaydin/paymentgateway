import { MonitoringLogsView } from "@/components/views/monitoring-views";
export const metadata = { title: "Detaylı Loglar" };
export default async function Page({ searchParams }: { searchParams: Promise<{ provider?: string }> }) {
  const { provider } = await searchParams;
  return <MonitoringLogsView initialProvider={provider} />;
}
