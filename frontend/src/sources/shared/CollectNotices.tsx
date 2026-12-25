import { Link, useLocation } from "react-router-dom";

import { WarningBox } from "@/components/warning-box";
import {
  hasRole,
  useCredentialsQuery,
  useMeQuery,
  type PlatformId,
} from "@/data";

// Who may collect, and whether the platform has a working credential, for
// a collect form. `credentials` (the working ones) and `hasCredential` are
// undefined until known, and for viewers, who can't list credentials.
export function useCollectAccess(platform: PlatformId) {
  const { data: currentUser } = useMeQuery();
  const canCollect = hasRole(currentUser?.role, "researcher");
  const credentialsQuery = useCredentialsQuery({ enabled: canCollect });
  const credentials = credentialsQuery.data?.filter(
    (c) => c.platform === platform && c.status === "active",
  );
  const hasCredential = credentials && credentials.length > 0;
  return { currentUser, canCollect, credentials, hasCredential };
}

// Shown to viewers, who can read data but not start collections.
export function CollectRoleNotice() {
  const { data: currentUser } = useMeQuery();
  if (!currentUser || hasRole(currentUser.role, "researcher")) return null;
  return (
    <WarningBox
      variant="warning"
      text="Your role (viewer) can read data but not start collections. Ask an admin for the researcher role."
    />
  );
}

// Warns that a collection would fail without a working credential; admins
// get a link to Credentials (keeping the selected source).
export function MissingCredentialNotice({ text }: { text: string }) {
  const { data: currentUser } = useMeQuery();
  const { search } = useLocation();
  return (
    <div className="space-y-1">
      <WarningBox variant="warning" text={text} />
      <p className="text-xs text-(--color-secondary-muted)">
        {hasRole(currentUser?.role, "admin") ? (
          <>
            Add one under{" "}
            <Link
              to={`/credentials${search}`}
              className="font-semibold underline"
            >
              Credentials
            </Link>
            .
          </>
        ) : (
          "Ask an admin to add one under Credentials."
        )}
      </p>
    </div>
  );
}
