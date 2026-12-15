/*
 * Copyright 2025 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import {useEffect, useState, useSyncExternalStore} from 'react';
import {Button, toast} from '@clidey/ux';
import {getStoredConsentState, onConsentChange, remoteAnalyticsAllowed, setAnalyticsChoice} from '../../config/posthog';
import {getAppName} from '../../config/features';
import {useTranslation} from '../../hooks/use-translation';
import {ExternalLink} from '../../utils/external-links';

/** Presents the telemetry choice using the shared UX toast stack. */
export const PosthogConsentBanner = () => {
    const { t } = useTranslation('components/analytics-preferences');
    const appName = getAppName();
    const consent = useSyncExternalStore(onConsentChange, () => getStoredConsentState());
    const [dismissed, setDismissed] = useState(false);

    useEffect(() => {
        if (dismissed || !remoteAnalyticsAllowed() || consent !== 'unknown') return;

        const id = toast(t('choiceTitle', { appName }), {
            id: 'posthog-consent-notice',
            testId: 'posthog-consent-notice',
            description: <>
                <p>{t('choiceMessage')}</p>
                <p className="mt-2">
                    {t('choiceDetails')}{' '}
                    <ExternalLink className="whitespace-nowrap underline" href="https://whodb.com/privacy">{t('privacy')}</ExternalLink>
                </p>
                <div className="mt-3 flex flex-wrap justify-end gap-2">
                    <Button type="button" variant="outline" size="sm" onClick={() => { setAnalyticsChoice('product', false); }}>{t('declineAnalytics')}</Button>
                    <Button type="button" variant="outline" size="sm" onClick={() => { setAnalyticsChoice('product', true); }}>{t('allowAnalytics')}</Button>
                </div>
            </>,
            duration: Infinity,
            closeButton: true,
            onDismiss: () => { setDismissed(true); },
        });

        return () => { toast.dismiss(id); };
    }, [appName, consent, dismissed, t]);

    return null;
};
