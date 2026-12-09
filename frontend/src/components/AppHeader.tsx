import { IconButton, Tappable } from '@vkontakte/vkui';

import {
    Icon28MoonOutline,
    Icon28SunOutline,
    Icon56LogoVkColor,
} from '@vkontakte/icons';

type AppHeaderProps = {
    appearance: 'light' | 'dark';
    onToggleTheme: () => void;
    onHome: () => void;
    homeDisabled: boolean;
};

export default function AppHeader({ appearance, onToggleTheme, onHome, homeDisabled }: AppHeaderProps) {
    const isDark = appearance === 'dark';
    const themeLabel = isDark ? 'Включить светлую тему' : 'Включить тёмную тему';

    return (
        <header className="app-header">
            <Tappable
                Component="button"
                type="button"
                className="app-header__brand"
                hoverMode="opacity"
                activeMode="opacity"
                focusVisibleMode="outside"
                aria-label="CV Match: на главную"
                disabled={homeDisabled}
                onClick={onHome}
            >
                <Icon56LogoVkColor aria-hidden="true" />

                <span>CV Match</span>
            </Tappable>

            <IconButton
                className="app-header__theme"
                type="button"
                label={themeLabel}
                title={themeLabel}
                aria-pressed={isDark}
                onClick={onToggleTheme}
            >
                {isDark
                    ? <Icon28SunOutline aria-hidden="true" />
                    : <Icon28MoonOutline aria-hidden="true" />}
            </IconButton>
        </header>
    );
}
