package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/identity"
)

// newProblem returns an about:blank problem with a detail.
func newProblem(status int, detail string) gen.Problem {
	return gen.Problem{Type: aboutBlank, Title: http.StatusText(status), Status: int32(status), Detail: &detail} //nolint:gosec // G115: an HTTP status
}

// unavailable is the detail of every 503 of the auth operations; the cause
// (a store error) is not shown, since it may hold internals.
const unavailable = "the user store is unavailable"

func unavailableProblem() gen.UnavailableApplicationProblemPlusJSONResponse {
	return gen.UnavailableApplicationProblemPlusJSONResponse(newProblem(http.StatusServiceUnavailable, unavailable))
}

// GetAuthSetup tells the UI whether to offer sign-up.
func (o *operations) GetAuthSetup(ctx context.Context, _ gen.GetAuthSetupRequestObject) (gen.GetAuthSetupResponseObject, error) {
	if o.opts.Auth == nil {
		return gen.GetAuthSetup503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
	}
	open, err := o.opts.Auth.SignUpOpen(ctx)
	if err != nil {
		return setupError(err)
	}
	return gen.GetAuthSetup200JSONResponse{SignupOpen: open}, nil
}

func setupError(error) (gen.GetAuthSetupResponseObject, error) {
	return gen.GetAuthSetup503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
}

// SignUp creates the first user and logs them in.
func (o *operations) SignUp(ctx context.Context, req gen.SignUpRequestObject) (gen.SignUpResponseObject, error) {
	if o.opts.Auth == nil {
		return gen.SignUp503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
	}
	b := req.Body
	s, err := o.opts.Auth.SignUp(ctx, b.Email, b.Name, b.Password)
	if err != nil {
		return signUpError(err)
	}
	return gen.SignUp201JSONResponse{SessionStartedJSONResponse: started(ctx, s)}, nil
}

// signUpError maps a refused sign-up to its response. Only the client
// errors show the error text: it says what was wrong with the request.
func signUpError(err error) (gen.SignUpResponseObject, error) {
	switch {
	case errors.Is(err, identity.ErrInvalid):
		return gen.SignUp400ApplicationProblemPlusJSONResponse{
			BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(newProblem(http.StatusBadRequest, err.Error())),
		}, nil
	case errors.Is(err, identity.ErrSignUpClosed):
		return gen.SignUp403ApplicationProblemPlusJSONResponse(newProblem(http.StatusForbidden, err.Error())), nil
	default:
		return gen.SignUp503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
	}
}

// LogIn checks the email and password and starts a session.
func (o *operations) LogIn(ctx context.Context, req gen.LogInRequestObject) (gen.LogInResponseObject, error) {
	if o.opts.Auth == nil {
		return gen.LogIn503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
	}
	s, err := o.opts.Auth.LogIn(ctx, req.Body.Email, req.Body.Password)
	if err != nil {
		return logInError(err)
	}
	return gen.LogIn200JSONResponse{SessionStartedJSONResponse: started(ctx, s)}, nil
}

// logInError maps a refused login to its response: one answer for a wrong
// email and a wrong password.
func logInError(err error) (gen.LogInResponseObject, error) {
	if errors.Is(err, identity.ErrUnauthenticated) {
		return gen.LogIn401ApplicationProblemPlusJSONResponse(newProblem(http.StatusUnauthorized, "wrong email or password")), nil
	}
	return gen.LogIn503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
}

// GetSession returns the caller's session (authenticate ran first).
func (o *operations) GetSession(ctx context.Context, _ gen.GetSessionRequestObject) (gen.GetSessionResponseObject, error) {
	p := principalFrom(ctx)
	return gen.GetSession200JSONResponse(session(p.User(), p.SessionExpiresAt(), p.CSRFToken())), nil
}

// LogOut ends the caller's session and clears the cookie.
func (o *operations) LogOut(ctx context.Context, _ gen.LogOutRequestObject) (gen.LogOutResponseObject, error) {
	if token := sessionTokenFrom(ctx); o.opts.Auth != nil && token != "" {
		if err := o.opts.Auth.LogOut(ctx, token); err != nil {
			return logOutError(err)
		}
	}
	cleared := sessionCookie(ctx, "", time.Time{})
	return gen.LogOut204Response{Headers: gen.LogOut204ResponseHeaders{SetCookie: &cleared}}, nil
}

func logOutError(error) (gen.LogOutResponseObject, error) {
	return gen.LogOut503ApplicationProblemPlusJSONResponse{UnavailableApplicationProblemPlusJSONResponse: unavailableProblem()}, nil
}

func started(ctx context.Context, s identity.Session) gen.SessionStartedJSONResponse {
	return gen.SessionStartedJSONResponse{
		Body:    session(s.User, s.ExpiresAt, s.CSRFToken),
		Headers: gen.SessionStartedResponseHeaders{SetCookie: sessionCookie(ctx, s.Token, s.ExpiresAt)},
	}
}

func session(u identity.User, expires time.Time, csrf string) gen.Session {
	s := gen.Session{
		User: gen.User{
			Id:            u.ID,
			Email:         u.Email,
			Name:          u.Name,
			InstanceAdmin: u.InstanceAdmin,
			CreatedAt:     u.CreatedAt.UTC(),
		},
		ExpiresAt: expires.UTC(),
	}
	if csrf != "" {
		s.CsrfToken = &csrf
	}
	return s
}
