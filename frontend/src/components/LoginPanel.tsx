import {
    Button,
    Div,
    FormItem,
    FormStatus,
    Group,
    Input,
} from '@vkontakte/vkui';
import { useState, type FormEvent } from 'react';
import { observer } from 'mobx-react-lite';

import type { CandidateStore } from '../state/candidateStore';
import { texts } from '../texts';
import ErrorMessage from './ErrorMessage';
import { validateEmail, validateLoginPassword } from '../validation/forms';

import './LoginPanel.css';

type LoginPanelProps = {
    store: CandidateStore;
};

const LoginPanel = observer(function LoginPanel({ store }: LoginPanelProps) {
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');

    const [emailTouched, setEmailTouched] = useState(false);
    const [passwordTouched, setPasswordTouched] = useState(false);

    const emailValidationError = validateEmail(email);
    const passwordValidationError = validateLoginPassword(password);

    const emailError = emailValidationError || store.authFieldErrors.email || '';
    const passwordError = passwordValidationError || store.authFieldErrors.password || '';

    const canSubmit = emailValidationError === '' && passwordValidationError === '';

    const showEmailError = emailTouched && emailError !== '';
    const showPasswordError = passwordTouched && passwordError !== '';

    const isLoading = store.authState === 'loading';

    function handleSubmit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();

        setEmailTouched(true);
        setPasswordTouched(true);

        if (!canSubmit || isLoading) {
            return;
        }

        void store.login(email, password);
    }

    return (
        <main className="login-page">
            <section className="login-card" aria-labelledby="login-title">
                <header className="login-card__header">
                    <h1 id="login-title" className="login-card__title">
                        {texts.auth.loginTitle}
                    </h1>

                    <p className="login-card__description">
                        {texts.auth.loginDescription}
                    </p>
                </header>

                <form onSubmit={handleSubmit} noValidate aria-busy={isLoading}>
                    <Group mode="plain" separator="hide">
                        <FormItem
                            top={texts.auth.email}
                            htmlFor="login-email"
                            status={showEmailError ? 'error' : 'default'}
                            bottom={showEmailError ? emailError : undefined}
                            bottomId="login-email-error"
                        >
                            <Input
                                id="login-email"
                                name="email"
                                type="email"
                                placeholder={texts.auth.enterEmail}
                                autoComplete="username"
                                value={email}
                                disabled={isLoading}
                                aria-invalid={showEmailError}
                                aria-describedby={showEmailError ? 'login-email-error' : undefined}
                                onChange={(e) => {
                                    setEmail(e.currentTarget.value);
                                    store.clearAuthFieldError('email');
                                }}
                                onBlur={() => setEmailTouched(true)}
                            />
                        </FormItem>

                        <FormItem
                            top={texts.auth.password}
                            htmlFor="login-password"
                            status={showPasswordError ? 'error' : 'default'}
                            bottom={showPasswordError ? passwordError : undefined}
                            bottomId="login-password-error"
                        >
                            <Input
                                id="login-password"
                                name="password"
                                type="password"
                                placeholder={texts.auth.enterPassword}
                                autoComplete="current-password"
                                value={password}
                                disabled={isLoading}
                                aria-invalid={showPasswordError}
                                aria-describedby={showPasswordError ? 'login-password-error' : undefined}
                                onChange={(e) => {
                                    setPassword(e.currentTarget.value);
                                    store.clearAuthFieldError('password');
                                }}
                                onBlur={() => setPasswordTouched(true)}
                            />
                        </FormItem>

                        <ErrorMessage>{store.authError}</ErrorMessage>

                        {store.authNotice !== '' && (
                            <Div>
                                <FormStatus role="status">
                                    {store.authNotice}
                                </FormStatus>
                            </Div>
                        )}

                        {isLoading && (
                            <Div role="status" aria-live="polite">
                                {texts.auth.checking}
                            </Div>
                        )}

                        <Div>
                            <Button
                                type="submit"
                                size="l"
                                stretched
                                loading={isLoading}
                                disabled={!canSubmit || isLoading}
                                aria-label={isLoading ? texts.auth.signingIn : texts.action.signIn}
                            >
                                {isLoading ? texts.auth.signingIn : texts.action.signIn}
                            </Button>
                        </Div>

                        <Div className="auth-switch">
                            <span>
                                {texts.auth.noAccount}
                            </span>

                            <Button
                                type="button"
                                mode="link"
                                size="m"
                                disabled={isLoading}
                                onClick={() => store.setScreen('register')}
                            >
                                {texts.action.signUp}
                            </Button>
                        </Div>
                    </Group>
                </form>
            </section>
        </main>
    );
});

export default LoginPanel;

