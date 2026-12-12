import type { ReactNode, SubmitEvent } from "react";
import { CircleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// AuthCard is the frame of the login and sign-up forms.
export function AuthCard(props: {
  title: string;
  description: string;
  submit: string;
  pending: boolean;
  error: string | undefined;
  onSubmit: (form: FormData) => void;
  children: ReactNode;
  footer: ReactNode;
}) {
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    props.onSubmit(new FormData(e.currentTarget));
  };
  return (
    <section className="mx-auto flex w-full max-w-sm flex-col gap-4 pt-8">
      <Card>
        <CardHeader>
          <CardTitle className="text-xl tracking-tight">
            <h1>{props.title}</h1>
          </CardTitle>
          <CardDescription>{props.description}</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="flex flex-col gap-4" onSubmit={submit}>
            {props.children}
            {props.error !== undefined && (
              <p role="alert" className="flex items-center gap-2 text-sm text-destructive">
                <CircleAlert className="size-4 shrink-0" aria-hidden />
                {props.error}
              </p>
            )}
            <Button type="submit" disabled={props.pending}>
              {props.submit}
            </Button>
          </form>
        </CardContent>
      </Card>
      <p className="text-center text-sm text-muted-foreground">{props.footer}</p>
    </section>
  );
}

// Field is one labelled input.
export function Field(props: {
  name: string;
  label: string;
  type: string;
  autoComplete: string;
  hint?: string;
  minLength?: number;
}) {
  const hintId = `${props.name}-hint`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={props.name}>{props.label}</Label>
      <Input
        id={props.name}
        name={props.name}
        type={props.type}
        autoComplete={props.autoComplete}
        required
        {...(props.minLength === undefined ? {} : { minLength: props.minLength })}
        {...(props.hint === undefined ? {} : { "aria-describedby": hintId })}
      />
      {props.hint !== undefined && (
        <p id={hintId} className="text-xs text-muted-foreground">
          {props.hint}
        </p>
      )}
    </div>
  );
}

// field reads a form value as a string ("" when absent).
export function field(form: FormData, name: string): string {
  const v = form.get(name);
  return typeof v === "string" ? v : "";
}
