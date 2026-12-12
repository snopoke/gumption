import { Link, useNavigate } from "@tanstack/react-router";
import { AuthCard, Field, field } from "./AuthCard";
import { useSignUp } from "./useSession";

const minPassword = 12;

// SignUpPage creates the install's first user, who becomes its admin.
export function SignUpPage() {
  const signUp = useSignUp();
  const navigate = useNavigate();
  return (
    <AuthCard
      title="Set up Gumption"
      description="Create the first account. It becomes the admin of this install; everyone else joins by invite."
      submit={signUp.isPending ? "Creating account…" : "Create admin account"}
      pending={signUp.isPending}
      error={signUp.error?.message}
      onSubmit={(form) => {
        signUp.mutate(
          { name: field(form, "name"), email: field(form, "email"), password: field(form, "password") },
          { onSuccess: () => void navigate({ to: "/" }) },
        );
      }}
      footer={
        <>
          Already have an account?{" "}
          <Link to="/login" className="text-foreground underline underline-offset-4">
            Log in
          </Link>
        </>
      }
    >
      <Field name="name" label="Name" type="text" autoComplete="name" />
      <Field name="email" label="Email" type="email" autoComplete="username" />
      <Field
        name="password"
        label="Password"
        type="password"
        autoComplete="new-password"
        minLength={minPassword}
        hint={`At least ${String(minPassword)} characters.`}
      />
    </AuthCard>
  );
}
