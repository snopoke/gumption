import { Navigate } from "@tanstack/react-router";
import { CircleAlert, LoaderCircle } from "lucide-react";
import type { ReactNode } from "react";
import { useSession, useSignUpOpen } from "./useSession";

// AuthGate shows its children only to a logged-in user. Anyone else goes to
// the login page, or to sign-up while the install has no user.
export function AuthGate({ children }: { children: ReactNode }) {
  const session = useSession();
  const anonymous = session.data?.status === "anonymous";
  const signUpOpen = useSignUpOpen();
  if (session.isPending || (anonymous && signUpOpen.isPending)) {
    return (
      <p className="mx-auto flex items-center gap-2 pt-16 text-sm text-muted-foreground" aria-live="polite">
        <LoaderCircle className="size-4 animate-spin" aria-hidden />
        Checking your session
      </p>
    );
  }
  if (session.isError) {
    return (
      <p role="alert" className="mx-auto flex items-center gap-2 pt-16 text-sm text-destructive">
        <CircleAlert className="size-4" aria-hidden />
        Could not check your session: {session.error.message}
      </p>
    );
  }
  if (anonymous) {
    return <Navigate to={signUpOpen.data === true ? "/signup" : "/login"} replace />;
  }
  return children;
}
