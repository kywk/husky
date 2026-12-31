# Named sessions and company LDAP

English | [繁體中文](../../api/session.md)

The browser restores its sign-in state with `GET /api/v1/session`. When Husky is deployed under `/husky/`, it uses `/husky/api/v1/session`.

Since the TW phase, Husky authenticates **directly against the company LDAP or AD**. The OIDC routes (`/auth/callback`) and dependencies are gone. The only modes are `ldap` and `development`, which is for development environments.

## Endpoints

### `GET /api/v1/session`

| HTTP | Response |
| --- | --- |
| 200 | [A valid session](../../api/session.json). `user.id` is the stable Husky user ID, and `user.displayName` and the optional `user.email` are the current profile. `expiresAt` is the absolute expiry time. Send `csrfToken` in `X-CSRF-Token` with every write. |
| 401 | `{"code":"unauthenticated"}`. There is no valid cookie, the session has expired or was revoked, or the user is disabled. |
| 404 | `{"code":"auth_not_enabled"}`. The API runs in development mode (`HUSKY_AUTH_MODE=development`). |
| 503 | `{"code":"authentication_unavailable"}`. The session can’t be looked up right now. |

Responses have `Cache-Control: no-store`.

### `POST /auth/login`

The sign-in page sends the company account and password as `Content-Type: application/json`, without a cross-site redirect:

```json
{
  "username": "alice",
  "password": "secret"
}
```

- **Security checks**:
  1. The `Origin` header must match the `scheme://host` of `HUSKY_PUBLIC_BASE_URL` exactly.
  2. An empty `username` or `password` is refused, which prevents anonymous LDAP binds. Query characters are escaped with `ldap.EscapeFilter`.
  3. The API limits attempts by source IP and by account, to prevent brute force and AD lockouts.
  4. The request and response have `Cache-Control: no-store`. The password is never written to logs or audit tables.

| HTTP | Response |
| --- | --- |
| 200 | Returns the same `Session` JSON as `GET /api/v1/session` and sets a `__Secure-husky_session` cookie for the deployment path (`Secure`, `HttpOnly`, `SameSite=Lax`). The frontend can open the original deep link without a full page load. If the request had an old session cookie, that session is revoked before the new one is issued. |
| 400 | `{"code":"invalid_request"}`. A required field is missing or the request is not JSON. |
| 401 | `{"code":"invalid_credentials"}`. The account doesn’t exist, the search is not unique, the password is wrong, or the LDAP account is disabled or locked. One code for all cases, so that it doesn’t reveal whether an account exists. |
| 403 | `{"code":"forbidden"}`. The Origin doesn’t match, the account is disabled in Husky, or the password is right but the account is not in an allowed LDAP group. |
| 429 | `{"code":"rate_limited"}`. Too many attempts. The response has a `Retry-After` header. |
| 503 | `{"code":"authentication_unavailable"}`. LDAP can’t be reached or timed out. |

### `POST /auth/logout`

Checks the `__Secure-husky_session` cookie, `Origin` and `X-CSRF-Token`, revokes the session in the database and clears the cookie. Always returns `204 No Content`.

Under `/husky/`, all external paths above start with `/husky`. In `ldap` mode, `Authorization: Bearer` requests to the API for people are refused with `401`. If a write (anything other than `GET`, `HEAD` or `OPTIONS`) with a valid session has a missing or wrong `X-CSRF-Token` or an unexpected `Origin`, the response is `403 {"code":"forbidden"}`.

## LDAP environment variables

| Variable | Required | Description and default |
| --- | --- | --- |
| `HUSKY_AUTH_MODE` | Yes | `ldap` or `development`. Not set means `development`. |
| `HUSKY_PUBLIC_BASE_URL` | In `ldap` | The public HTTPS address, such as `https://husky.example/husky/`. Used for the cookie `Path`, HSTS and the `Origin` check. |
| `HUSKY_LDAP_URL` | In `ldap` | `ldaps://host:636` or `ldap://host:389`. `ldap://` requires `HUSKY_LDAP_STARTTLS=true`, otherwise startup fails. |
| `HUSKY_LDAP_STARTTLS` | No | `true` or `false` (default). Must be `true` with `ldap://`. |
| `HUSKY_LDAP_CA_FILE` | No | Path of a company CA in PEM format, added to the system certificate pool. TLS 1.2 or later is always required. |
| `HUSKY_LDAP_ISSUER` | No | A stable directory identifier stored in `user_identities.issuer`. The default is the normalized `HUSKY_LDAP_URL + "/" + HUSKY_LDAP_BASE_DN`. |
| `HUSKY_LDAP_BIND_DN` | No | DN of the service account for searches. Recommended for company AD and closed directories. |
| `HUSKY_LDAP_BIND_PASSWORD_FILE` | With a bind DN | Path of the service account’s password file, such as `/etc/husky/ldap-bind-password` with `chmod 400`. |
| `HUSKY_LDAP_BASE_DN` | In `ldap` | Base DN of the user search, such as `DC=corp,DC=example,DC=com`. |
| `HUSKY_LDAP_USER_FILTER` | No | User search filter with one `%s`. The default is `(&(objectClass=person)(uid=%s))`. For AD, use `(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))`. |
| `HUSKY_LDAP_USER_ID_ATTR` | No | Immutable attribute that identifies a user. The default is `entryUUID`. For AD, use `objectGUID`, whose 16 bytes are converted to a standard UUID string. If the attribute is missing, sign-in is refused. |
| `HUSKY_LDAP_DISPLAY_NAME_ATTR` | No | Display name attribute, `displayName` by default. If empty, `cn` is used, then the account name. |
| `HUSKY_LDAP_EMAIL_ATTR` | No | Email attribute, `mail` by default. |
| `HUSKY_LDAP_GROUP_ATTR` | No | Group attribute of the user entry, `memberOf` by default. |
| `HUSKY_LDAP_GROUP_BASE_DN` | No | Base DN of the group search when the directory has no `memberOf`. |
| `HUSKY_LDAP_GROUP_FILTER` | No | Group search filter used with `GROUP_BASE_DN`, such as `(&(objectClass=groupOfNames)(member=%s))`. |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | One of these two | DN of a group that may sign in. Separate several with commas. Membership in any one is enough. AD supports nested group rules. |
| `HUSKY_LDAP_ALLOW_ANY_USER` | One of these two | `true` admits every account that passes the LDAP bind. If neither this nor `REQUIRED_GROUP_DN` is set, startup fails. |
| `HUSKY_LDAP_TIMEOUT` | No | Timeout for LDAP connections and searches, `10s` by default. |
| `HUSKY_SESSION_TTL` | No | Absolute lifetime of a session. The default and maximum are `1h`. |

## Shared Go interface

`*store.Store` implements `provider.SessionStore` in `internal/provider/session.go`. The identity type was renamed from `OIDCIdentity` to `domain.ExternalIdentity`, with the fields `Issuer`, `Subject`, `DisplayName` and `Email`.

| Operation | Contract |
| --- | --- |
| `CreateSession(ctx, identity, lifetime)` | Takes the `issuer`, `subject`, display name, email and lifetime verified by LDAP. Binds the exact `(issuer, subject)` to `users`, creating a UUID on the first sign-in and updating the profile later, and issues a session. Returns `provider.ErrUserDisabled` for a disabled user. |
| `LookupSession(ctx, token)` | Returns the profile, the fixed expiry time and a CSRF token derived with HMAC. A session that is missing, invalid, expired, revoked or of a disabled user returns `provider.ErrInvalidSession`. |
| `RevokeSession(ctx, token)` | Revokes one session. |
| `RevokeUserSessions(ctx, userID)` | Revokes all sessions of the user. |
| `DisableUser(ctx, userID)` | Disables the user and revokes their sessions. |

## Authorization and attribution

`Session.Subject()` of a valid session returns `domain.Subject`. In `ldap` mode the subject falls under the global management policy, and `Subject.ID` (the UUID in `users.id`) is written to operator fields and comment authors. An account suspended in LDAP can’t sign in again. Its existing session ends within `HUSKY_SESSION_TTL`, or at once if an operator runs `husky-session disable <user-uuid>`.
