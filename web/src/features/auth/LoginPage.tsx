import { Link, useNavigate } from "@tanstack/react-router";
import { AuthCard, Field, field } from "./AuthCard";
import { useLogIn, useSignUpOpen } from "./useSession";

// LoginPage starts a browser session with an email and password.
export function LoginPage() {
  const logIn = useLogIn();
  const signUpOpen = useSignUpOpen();
  const navigate = useNavigate();
  return (
    <AuthCard
      title="Log in to Gumption"
      description="Use the email and password of your account."
      submit={logIn.isPending ? "Logging in…" : "Log in"}
      pending={logIn.isPending}
      error={logIn.error?.message}
      onSubmit={(form) => {
        logIn.mutate(
          { email: field(form, "email"), password: field(form, "password") },
          { onSuccess: () => void navigate({ to: "/" }) },
        );
      }}
      footer={
        signUpOpen.data === true ? (
          <>
            No account yet?{" "}
            <Link to="/signup" className="text-foreground underline underline-offset-4">
              Create the first one
            </Link>
          </>
        ) : (
          "New here? Ask an admin of this install for an invite."
        )
      }
    >
      <Field name="email" label="Email" type="email" autoComplete="username" />
      <Field name="password" label="Password" type="password" autoComplete="current-password" />
    </AuthCard>
  );
}
