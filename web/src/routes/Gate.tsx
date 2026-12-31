import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Shell } from "../components/Shell";
import { LoadError, Loading } from "../components/ui";
import { LoginPage } from "../features/auth/LoginPage";
import { RecoveryCodesPage, TotpSetupPage, TotpVerifyPage } from "../features/auth/TotpPages";
import { sessionQuery } from "../features/auth/session";

/** Shows the page that matches the session. The address never changes, so
 * signing in brings people back to the page they asked for. */
export function Gate() {
  const client = useQueryClient();
  const session = useQuery(sessionQuery);
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);

  // First: a background refresh of the session must not hide the codes.
  if (recoveryCodes)
    return (
      <RecoveryCodesPage
        codes={recoveryCodes}
        onDone={() => {
          void client.invalidateQueries(sessionQuery).then(() => setRecoveryCodes(null));
        }}
      />
    );
  if (session.isPending) return <Loading />;
  if (session.data === undefined)
    return <LoadError error={session.error} retry={() => void session.refetch()} />;
  if (session.data === null) return <LoginPage />;
  switch (session.data.state) {
    case "totp_required":
      return <TotpVerifyPage />;
    case "totp_setup_required":
      return <TotpSetupPage onEnabled={setRecoveryCodes} />;
    case "active":
      return <Shell user={session.data.user} />;
  }
}
