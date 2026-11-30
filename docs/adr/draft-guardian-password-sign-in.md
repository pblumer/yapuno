# ADR-DRAFT: Guardians sign in with e-mail address and password

- **Status:** Proposed
- **Implementation:** Landed as an engineering preview for synthetic families
- **Date:** 2026-11-29
- **Deciders:** maintainers

## Context and problem statement

Guardians signed in with a one-time link sent by e-mail for every sign-in ([passwordless e-mail ADR draft](draft-guardian-passwordless-email.md)). The maintainer asked for an ordinary sign-in with a user name and password, because parents know it and handle it without help.

The link has real costs on a phone, and they are not only a matter of habit. The guardian leaves the page for the mail app. On a phone the link often opens in a different browser from the one where the sign-in started, so the session lands in the wrong place. A sign-in also fails when mail is late, filtered as spam or not sent at all.

Registration stays as it is: the first family is provisioned offline, further families only by invitation ([invited self-registration ADR draft](draft-invited-self-registration.md)).

## Decision drivers

- Familiar sign-in on a phone without switching apps.
- Do not invent crypto (AGENTS.md invariant 9): use a maintained password hash.
- No account enumeration through answers or timing.
- A forgotten password must be recoverable without the operator.
- Revocation, deactivation and the emergency lock must keep working.
- Go standard library first; a dependency needs a reason.

## Considered options

1. **Keep the e-mail link.** No password to leak or reuse. Every sign-in needs the mailbox, with the problems above.
2. **One-time code by e-mail**, typed on the same page. This solves the browser switch, but every sign-in still waits for mail.
3. **E-mail address and password; the link only to choose a password** (proposed).
4. **Passkeys (WebAuthn).** Strongest and simplest once set up, and resistant to phishing. It needs a WebAuthn library with several dependencies, tests on real devices, and recovery all the same.
5. **Separate user name.** Something more to forget. The address is still needed for recovery, and user names add a uniqueness and enumeration surface.

## Proposed decision outcome

Chosen option (if approved): **3, with the e-mail address as the user name.**

### Sign-in

`POST /login` takes the address and the password.

- The request must come from a page of this origin (`internal/sameorigin`). Otherwise a form on another site could sign the browser in to an account that site controls (login CSRF).
- A wrong password, an unknown address, a guardian without a password, and a deactivated or locked guardian all get the same answer and status (`401`).
- Every case runs one Argon2id computation, against a stand-in hash when there is no real one, so timing does not tell the cases apart.
- After ten wrong passwords for one address within fifteen minutes, that address cannot sign in with a password until the window ends (`429`). Choosing a new password through a link ends the pause at once, so the pause cannot lock a guardian out for good.
- The table of failures is bounded. When it is full, sign-in is refused rather than left unlimited.

### Choosing a password

The existing link flow (`/login/reset` → `POST /login/request` → `/login/verify`) now leads to a form for a new password, entered twice.

- Opening the link spends nothing.
- The password rules are checked before the link is spent, so a typo costs only another try.
- Saving the password does the following, in this order:
  1. stores the hash;
  2. ends every other session of the guardian, remembered ones included;
  3. invalidates the guardian's other unused links;
  4. signs in on this device.
- Provisioned guardians start without a password and choose one this way. The operator never handles passwords.

### Invited registration

The last step of the registration, reached through the confirmation link, asks for the password. The identity is stored together with its hash in one write.

### Password rules

- 15 to 128 characters, counted as characters, not bytes. Fifteen is what NIST SP 800-63B-4 asks for when a password is the only factor. Spaces and every printable character are allowed. Control characters and invalid UTF-8 are not.
- No composition rules.
- The address itself is refused as a password.

### Storage

- Argon2id from `golang.org/x/crypto/argon2` (RFC 9106), parameters m = 19 MiB, t = 2, p = 1 (OWASP's first recommendation), 16-byte salt, 32-byte key.
- The hash is stored in PHC string form as `password_hash` on the guardian's entry in `guardians.json`, which remains `0600`.
- A stored hash with unknown form or parameters outside fixed bounds makes the file unreadable, as any other malformed entry does. This fails closed, and a tampered file cannot make one check take gigabytes.
- At most four hash computations run at once.

### Dependency

`golang.org/x/crypto` is pinned at v0.41.0, the last release that supports the Go 1.23 language version declared in `go.mod`.

- It is maintained by the Go team under the BSD-3-Clause licence.
- Only `argon2` and its `blake2b` dependency are used; `golang.org/x/sys` comes in indirectly.
- Newer releases need Go 1.24. Raising the Go version is a separate decision.

### Consequences

**Positive:**
- Familiar sign-in that stays in one browser and works without waiting for mail.
- Password managers can store and fill the pair: the forms use `autocomplete="username"`, `current-password` and `new-password`.
- A new password ends sessions an intruder might hold.

**Negative / accepted trade-offs:**
- Passwords can be reused from other services, guessed, or phished. The link could only be phished through the mailbox.
- The mailbox remains enough to take over an account, because it can choose a new password. A password adds a path; it does not remove one.
- The limit per address does not stop guessing spread over many addresses, nor one address from many networks. The reverse proxy must rate-limit `POST /login`, as it already must for `POST /login/request`.
- The failure counter lives in memory: a restart resets it.
- An attacker who knows an address can pause its password sign-in for fifteen minutes by entering wrong passwords. The guardian can still choose a new password through a link.
- No check against lists of breached passwords. That needs a list that is kept up to date, or an external service.
- No Unicode normalisation: a password typed with a different composition of the same letter does not match. Normalisation would need `golang.org/x/text`.
- 15 characters are more than many parents are used to. The pages suggest a sentence that is easy to remember; a password manager removes the burden.
- No form to change the password while signed in; the link serves for that.
- A guardian without access to their mailbox cannot recover. The operator can only change the address in `guardians.json`.

**Open questions and review gates:**
- Passkeys as a second factor or as a replacement.
- A second factor before high-risk actions.
- A breached-password check.
- A shared failure counter for more than one instance.
- Independent security review.
- Tests on real iPhones and Android phones, including password manager autofill.

## Links

- [Passwordless e-mail ADR draft](draft-guardian-passwordless-email.md) (partly replaced by this draft)
- [Remembered sessions ADR draft](draft-guardian-remembered-sessions.md)
- [Guardian access lock ADR draft](draft-guardian-access-lock.md)
- [Invited self-registration ADR draft](draft-invited-self-registration.md)
- [Guardian browser login runtime](../planning/guardian-browser-login-runtime.md)
- [Guardian sign-in with password](../planning/guardian-password-sign-in.md)
