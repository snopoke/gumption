import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { setCsrfToken, useApi, type components } from "@/api";

export type Session = components["schemas"]["Session"];
type Problem = components["schemas"]["Problem"];

// SessionState is what the UI knows about the caller: logged in with a
// session, or anonymous (the server answered 401).
export type SessionState = { status: "authenticated"; session: Session } | { status: "anonymous" };

export const sessionKey = ["auth", "session"] as const;
const setupKey = ["auth", "setup"] as const;

// AuthError carries a refused request's problem detail for the form.
export class AuthError extends Error {
  constructor(
    readonly status: number,
    problem: Problem | undefined,
  ) {
    super(problem?.detail ?? problem?.title ?? `the server answered ${String(status)}`);
  }
}

// useSession reads GET /api/v1/auth/session. A 401 is not an error: it
// means nobody is logged in. It also hands the session's CSRF token to the
// client, which sends it on unsafe requests.
export function useSession() {
  const api = useApi();
  return useQuery({
    queryKey: sessionKey,
    queryFn: async ({ signal }): Promise<SessionState> => {
      const { data, error, response } = await api.GET("/api/v1/auth/session", { signal });
      if (response.status === 401) {
        setCsrfToken(api, undefined);
        return { status: "anonymous" };
      }
      if (data === undefined) {
        throw new AuthError(response.status, error);
      }
      setCsrfToken(api, data.csrf_token);
      return { status: "authenticated", session: data };
    },
    retry: false,
    staleTime: 60_000,
  });
}

// useSignUpOpen reads GET /api/v1/auth/setup: true while the install has no
// user, so the first visitor is offered sign-up.
export function useSignUpOpen() {
  const api = useApi();
  return useQuery({
    queryKey: setupKey,
    queryFn: async ({ signal }): Promise<boolean> => {
      const { data, error, response } = await api.GET("/api/v1/auth/setup", { signal });
      if (data === undefined) {
        throw new AuthError(response.status, error);
      }
      return data.signup_open;
    },
    retry: false,
  });
}

export interface Credentials {
  email: string;
  password: string;
}
export interface SignUpForm extends Credentials {
  name: string;
}

// useLogIn and useSignUp start a session; on success the session query
// holds it, so the gate lets the user in.
export function useLogIn() {
  const api = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: Credentials): Promise<Session> => {
      const { data, error, response } = await api.POST("/api/v1/auth/login", { body });
      if (data === undefined) {
        throw new AuthError(response.status, error);
      }
      return data;
    },
    onSuccess: (session) => {
      started(api, queryClient, session);
    },
  });
}

export function useSignUp() {
  const api = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: SignUpForm): Promise<Session> => {
      const { data, error, response } = await api.POST("/api/v1/auth/signup", { body });
      if (data === undefined) {
        throw new AuthError(response.status, error);
      }
      return data;
    },
    onSuccess: (session) => {
      started(api, queryClient, session);
      queryClient.setQueryData(setupKey, false);
    },
  });
}

function started(api: ReturnType<typeof useApi>, queryClient: ReturnType<typeof useQueryClient>, session: Session) {
  setCsrfToken(api, session.csrf_token);
  queryClient.setQueryData<SessionState>(sessionKey, { status: "authenticated", session });
}

// useLogOut ends the session (DELETE /api/v1/auth/session, with the CSRF
// header) and forgets every cached answer.
export function useLogOut() {
  const api = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (): Promise<void> => {
      const { error, response } = await api.DELETE("/api/v1/auth/session");
      if (!response.ok && response.status !== 401) {
        throw new AuthError(response.status, error);
      }
    },
    onSuccess: () => {
      setCsrfToken(api, undefined);
      queryClient.clear();
      queryClient.setQueryData<SessionState>(sessionKey, { status: "anonymous" });
    },
  });
}
