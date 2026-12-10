import { Shell } from "@/components/shell";
import { areaContext } from "@/lib/area";

export default async function MerchantLayout({ children }: { children: React.ReactNode }) {
  const c = await areaContext("merchant");
  return (
    <Shell area="merchant" prefix={c.prefix} ssoUrl={c.ssoUrl} docsUrl={c.docsUrl} edition={c.edition} user={{ name: c.user.name, email: c.user.email, tname: c.user.tname, trole: c.user.trole, roles: c.user.roles }}>
      {children}
    </Shell>
  );
}
