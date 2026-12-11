import { useEffect, useState } from 'react';
import { observer } from 'mobx-react-lite';

import {
    AdaptivityProvider,
    AppRoot,
    ConfigProvider,
    Panel,
    View,
} from '@vkontakte/vkui';

import AppHeader from './components/AppHeader';
import SessionPanel from './components/SessionPanel';
import LoginPanel from './components/LoginPanel';
import RegisterPanel from './components/RegisterPanel';
import CreateAnalysisPanel from './components/CreateAnalysisPanel';
import HistoryPanel from './components/HistoryPanel';
import AnalysisDetailPanel from './components/AnalysisDetailPanel';
import { createHttpApi } from './api/httpApi';
import { CandidateStore } from './state/candidateStore';

import './App.css';

type Appearance = 'light' | 'dark';

const themeStorageKey = 'cv-match-appearance';

const App = observer(function App() {
    const [store] = useState(() => new CandidateStore(createHttpApi()));
    const [appearance, setAppearance] = useState<Appearance>(initialAppearance);

    useEffect(() => {
        void store.checkSession();

        function verifyOnReturn() {
            if (document.visibilityState === 'visible' && store.user !== null) {
                void store.checkSession();
            }
        }

        document.addEventListener('visibilitychange', verifyOnReturn);

        return () => document.removeEventListener('visibilitychange', verifyOnReturn);
    }, [store]);

    useEffect(() => {
        try {
            localStorage.setItem(themeStorageKey, appearance);
        } catch {
            return;
        }
    }, [appearance]);

    function toggleTheme() {
        setAppearance((current) => current === 'light' ? 'dark' : 'light');
    }

    function goHome() {
        store.setScreen(store.user === null ? 'login' : 'list');
    }

    return (
        <ConfigProvider appearance={appearance}>
            <AdaptivityProvider>
                <AppRoot>
                    <div className="app-shell" style={{ colorScheme: appearance }}>
                        <AppHeader
                            appearance={appearance}
                            onToggleTheme={toggleTheme}
                            onHome={goHome}
                            homeDisabled={store.sessionState !== 'success' || store.authState === 'loading' || store.createState === 'loading'}
                        />

                        {store.sessionState === 'success' ? (
                            <View activePanel={store.screen} className="app-view">
                                <Panel id="login" mode="plain">
                                    <LoginPanel store={store} />
                                </Panel>

                                <Panel id="register" mode="plain">
                                    <RegisterPanel store={store} />
                                </Panel>

                                <Panel id="list" mode="plain">
                                    <HistoryPanel store={store} />
                                </Panel>

                                <Panel id="create" mode="plain">
                                    <CreateAnalysisPanel store={store} />
                                </Panel>

                                <Panel id="detail" mode="plain">
                                    <AnalysisDetailPanel store={store} />
                                </Panel>
                            </View>
                        ) : (
                            <SessionPanel
                                state={store.sessionState}
                                error={store.sessionError}
                                onRetry={store.checkSession}
                            />
                        )}
                    </div>
                </AppRoot>
            </AdaptivityProvider>
        </ConfigProvider>
    );
});

export default App;

function initialAppearance(): Appearance {
    try {
        const saved = localStorage.getItem(themeStorageKey);

        if (saved === 'light' || saved === 'dark') {
            return saved;
        }
    } catch {
        return systemAppearance();
    }

    return systemAppearance();
}

function systemAppearance(): Appearance {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}
