import { useNavigate } from "@tanstack/react-router";
import { LogOut } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useLogOut, useSession } from "./useSession";

// UserMenu shows who is logged in and logs them out. It renders nothing for
// an anonymous visitor.
export function UserMenu() {
  const session = useSession();
  const logOut = useLogOut();
  const navigate = useNavigate();
  if (session.data?.status !== "authenticated") {
    return null;
  }
  const { user } = session.data.session;
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className="hidden text-muted-foreground sm:inline" title={user.email}>
        {user.name}
      </span>
      <Button
        variant="ghost"
        size="sm"
        disabled={logOut.isPending}
        onClick={() => {
          logOut.mutate(undefined, { onSuccess: () => void navigate({ to: "/login" }) });
        }}
      >
        <LogOut aria-hidden />
        Log out
      </Button>
    </div>
  );
}
