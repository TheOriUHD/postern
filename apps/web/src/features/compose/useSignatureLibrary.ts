import { useEffect, useState } from "react";
import { useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";

/**
 * The signature library comes with the bootstrap and the change feed; fetched once more when it is
 * first needed, for a saved copy from before this app knew it. False until that answered (or
 * failed: offline shows what is saved).
 */
export function useSignatureLibrary(): boolean {
  const mc = useMC();
  const has = useHasCapability("signatureLibrary");
  const [done, setDone] = useState(false);
  useEffect(() => {
    if (!has) return;
    let live = true;
    void mc.api.signatures
      .list()
      .then(({ signatures }) => live && mc.store.replaceAll("signature", signatures))
      .catch(() => undefined)
      .finally(() => live && setDone(true));
    return () => {
      live = false;
    };
  }, [mc, has]);
  return done;
}
