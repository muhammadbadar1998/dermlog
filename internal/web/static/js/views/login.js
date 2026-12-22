import { api } from '../api.js';
import { el } from '../dom.js';

const ERROR_MESSAGES = {
  not_invited: 'This Google account has not been invited yet. Ask an admin for an invite link or allowlist entry.',
  account_disabled: 'This account has been deactivated by an admin.',
  oauth_failed: 'Google sign-in could not be completed. Please try again.',
  oauth_disabled: 'Google OAuth is not configured on this server yet.'
};

export function renderLoginView(root, { authConfig, inviteToken, errorCode, onLoggedIn }) {
  const errorBanner = errorCode
    ? el('div', { class: 'alert alert-error' }, ERROR_MESSAGES[errorCode] || 'Sign-in failed.')
    : null;

  const inviteBanner = inviteToken
    ? el('div', { class: 'alert alert-info' }, 'Invite link detected — sign in with Google below to activate your account.')
    : null;

  const googleHref = inviteToken
    ? `/auth/google/login?invite=${encodeURIComponent(inviteToken)}`
    : '/auth/google/login';

  let googleSection = null;
  if (authConfig.googleEnabled) {
    googleSection = el('a', {
      href: googleHref,
      class: 'btn btn-primary btn-block',
      style: { minHeight: '46px', fontSize: '15px' }
    }, 'Continue with Google');
  } else {
    googleSection = el('div', { class: 'alert alert-warn' },
      'Google OAuth credentials are not configured yet. Set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET in .env to enable Google sign-in.'
    );
  }

  let devSection = null;
  if (authConfig.devAuthEnabled) {
    const emailInput = el('input', {
      type: 'email',
      class: 'input',
      placeholder: 'you@example.com',
      value: authConfig.devAdminEmail || 'admin@localhost.test',
      required: true
    });
    const nameInput = el('input', {
      type: 'text',
      class: 'input',
      placeholder: 'Your name (optional)'
    });
    const errBox = el('div', { class: 'alert alert-error', hidden: true });
    const submitBtn = el('button', { type: 'submit', class: 'btn btn-block' }, 'Local Dev Sign In');

    const form = el('form', {
      class: 'stack',
      onsubmit: async (e) => {
        e.preventDefault();
        errBox.hidden = true;
        submitBtn.disabled = true;
        try {
          const res = await api.post('/auth/dev/login', {
            email: emailInput.value.trim(),
            name: nameInput.value.trim(),
            invite_token: inviteToken || ''
          }, { ignoreAuth: true });
          if (res.redirect) {
            window.location.assign(res.redirect);
            return;
          }
          onLoggedIn(res.user);
        } catch (err) {
          errBox.textContent = err.message;
          errBox.hidden = false;
        } finally {
          submitBtn.disabled = false;
        }
      }
    },
      el('div', { class: 'field' }, el('label', {}, 'Email'), emailInput),
      el('div', { class: 'field' }, el('label', {}, 'Name'), nameInput),
      errBox,
      submitBtn
    );

    devSection = el('div', { style: { marginTop: '18px' } },
      el('hr', { class: 'divider' }),
      el('div', { class: 'card-muted', style: { marginBottom: '10px', fontSize: '12px' } },
        'LOCAL DEV MODE ONLY — Uses the exact same invite-only authorization rules as Google OAuth.'
      ),
      form
    );
  }

  const card = el('div', { class: 'login-card' },
    el('img', { src: '/icons/icon.svg', alt: 'DermLog logo', class: 'login-logo' }),
    el('h1', { style: { margin: '0 0 6px', fontSize: '26px', letterSpacing: '-0.02em' } }, 'DermLog'),
    el('p', { class: 'card-muted', style: { margin: '0 0 20px' } },
      'Private, invite-only eczema journal. Track daily notes, moisturizing, sleep, photos, and test custom situation switches.'
    ),
    errorBanner,
    inviteBanner,
    googleSection,
    devSection
  );

  root.appendChild(el('div', { class: 'login-page' }, card));
}
