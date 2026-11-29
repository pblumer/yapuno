# Guardian sign-in with e-mail address and password

**Status:** engineering preview for synthetic families. Guardians sign in with their e-mail address and a password. A link sent by e-mail serves only to choose a password: the first time, and whenever it is forgotten. Decision record: [ADR draft: password sign-in](../adr/draft-guardian-password-sign-in.md).

## Flow

| Page | What happens |
|---|---|
| `/login` | Address, password and, where configured, «Auf diesem Gerät 30 Tage angemeldet bleiben». **Anmelden** leads to **Familie**. |
| `/login/reset` («Passwort vergessen oder noch keines?») | Address only. Yapuno sends a link that is valid for 10 minutes and once. |
| `/login/verify?token=…` (from the e-mail) | New password, entered twice. Saving signs the guardian in here, and signs them out everywhere else. |
| `/join/verify?token=…` (invited registration) | The last step of the registration asks for the password as well. |

## Existing installations

Nothing needs to be changed in the files. Guardians who were provisioned before, or with `yapuno-provision`, have no password yet. They choose one with **Passwort vergessen oder noch keines?** at their first sign-in. Until then a password sign-in fails with the usual answer.

## Rules a guardian meets

- At least 12 and at most 128 characters. Spaces, umlauts and every other printable character are allowed. Nothing else is required.
- The e-mail address itself is not accepted.
- A wrong password, an unknown address, a guardian without a password, and a deactivated or locked guardian all get the same answer: «E-Mail-Adresse oder Passwort stimmt nicht.»
- After 10 wrong passwords for one address within 15 minutes, that address cannot sign in with a password until the 15 minutes are over. A new password chosen through a link ends this pause at once.
- A new password ends every other session of the guardian, remembered ones included, and invalidates the guardian's other unused links.

## Operator notes

- The hash is stored as `password_hash` on the guardian's entry in `guardians.json`, which remains private (`0600`). It is an Argon2id hash in PHC form; the password itself is stored nowhere.
- An entry whose `password_hash` is not a valid hash within fixed bounds makes the whole file unreadable. Nobody can sign in until the entry is corrected.
- To make a guardian choose a new password, stop the server, remove `password_hash` from the entry and start it again. The guardian then uses «Passwort vergessen».
- A guardian who no longer has access to their mailbox cannot choose a new password. The operator can enter a new address in `guardians.json` after identifying the guardian out of band.
- **Put the reverse proxy's rate limit on `POST /login`**, as on `POST /login/request` and `POST /join/request`. The limit per address does not stop guessing spread over many addresses.
- The failure counter and the pending links live in memory: a restart resets both.

## Security properties (tested)

- **Sign-in:** a wrong password, an unknown address, a missing password, a deactivated guardian and a locked guardian give the same status and text. The forms are refused from another origin, including `Origin: null` without `Sec-Fetch-Site: same-origin`. Duplicate fields are refused.
- **Choosing a password:** a refused password and a refused origin do not spend the link. A used, unknown, malformed, expired or cancelled link is refused. A guardian deactivated after the link was sent is refused.
- **After a new password:** the other sessions end before the new one is issued, and the hash in the file verifies while the password appears nowhere. After a restart the password still signs in.
- **Stored hashes:** unknown algorithms, versions, parameters outside the bounds, short salts or keys and non-canonical encodings are refused.
- **Mutations:** each of these is detected by at least one test:
  - origin check, revocation, failure counting, active check, link cancellation, repeat check, re-check of the guardian, and forgiving after success, in `guardianlogin`;
  - origin check, password rules and storing the hash, in `signup`;
  - accepting a missing hash and the memory bound, in `guardianpassword`;
  - hash validation and refusing deactivated guardians, in `guardiandirectory`.

## Browser evidence (headless Chromium, not a physical device)

One scripted run through the real handler over TLS, at 320, 375 and 430 px, with touch emulation. 63 checks passed:

- the sign-in, error, reset, new-password and family pages have no horizontal overflow, and every target is at least 44 px;
- the `autocomplete` attributes for password managers are present;
- a guardian without a password gets the generic answer, and the address stays in the form while the password is cleared;
- the link arrives, the repeat check explains a mismatch, and saving signs in with a `Secure`, `HttpOnly`, `SameSite=Strict` cookie of 30 days;
- a second device signs in with the new password, and a wrong password is refused.

Chromium logged the deliberate `401` and `400` answers as failed resources; there were no script errors. These pages contain no script.

**Not verified:** real iPhone and Android phones, password manager autofill and saving (iCloud Keychain, Google Password Manager), screen readers, large text and landscape.
