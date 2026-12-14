// `partial` makes this file own only the Proxer service. A whole-project file
// would delete every omitted TokenBel resource on apply. The name is permanent
// once applied.
export const partial = 'tbel-proxy';

import { defineRailway, github, preserve, project, service } from 'railway/iac';

export default defineRailway(() => {
    // A different name makes apply create a second service instead of adopting the live one.
    const proxer = service('Proxer', {
        source: github('Red-Panda-Dev/tbel_proxy', {
            branch: 'main',
            checkSuites: true,
            rootDirectory: '/src',
        }),
        build: {
            builder: 'DOCKERFILE',
            dockerfilePath: '/src/Dockerfile',
            watchPatterns: ['/src/**', '.railway/railway.ts'],
        },
        healthcheck: '/health',
        replicas: { 'europe-west4-drams3a': 1 },
        deploy: {
            ipv6EgressEnabled: true,
            limitOverride: {
                containers: {
                    cpu: 2,
                    memoryBytes: 2_000_000_000,
                },
            },
        },
        networking: {
            privateNetworkEndpoint: 'tokenbel-proxy',
        },
        // Every key omitted here is deleted from the live service on apply.
        // preserve() keeps the secret value in Railway instead of this file.
        env: {
            TOKENBEL_PROXY_BEARER_TOKEN: preserve(),
            TOKENBEL_PROXY_CLIENT_PROFILE: 'firefox_117',
            TOKENBEL_PROXY_HTTPS_URL: preserve(),
            TOKENBEL_PROXY_SOCKS5_URL: preserve(),
        },
    });

    return project('TokenBel', {
        resources: [proxer],
    });
});
