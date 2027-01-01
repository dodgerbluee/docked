// GraphQL documents as plain strings (urql v4 parses them directly)

// --- Queries ---

export const ME_QUERY = /* GraphQL */ `
  query Me {
    me {
      id
      username
      name
      email
      role
      instanceAdmin
      hasPassword
      ssoConnections {
        provider
        displayName
        enabled
        connectedAt
        lastUsedAt
      }
      passwordChanged
      createdAt
      updatedAt
    }
  }
`;

export const SIGN_UP_STATUS_QUERY = /* GraphQL */ `
  query SignUpStatus {
    registrationOpen
    registrationCodeRequired
  }
`;

export const USER_PREFERENCES_QUERY = /* GraphQL */ `
  query UserPreferences {
    userPreferences {
      colorScheme
      disableTrackedAppsPage
      refreshingTogglesEnabled
    }
  }
`;

export const RUNNERS_QUERY = /* GraphQL */ `
  query Runners {
    runners {
      id
      name
      url
      enabled
      version
      latestVersion
      versionCheckedAt
      dockerEnabled
      lastHeartbeat
      healthStatus
      dockerStatusSince
      createdAt
      updatedAt
    }
  }
`;

export const UPDATE_RUNNER_MUTATION = /* GraphQL */ `
  mutation UpdateRunner($id: ID!, $input: UpdateRunnerInput!) {
    updateRunner(id: $id, input: $input) {
      id
      name
      url
      enabled
    }
  }
`;

export const DELETE_RUNNER_MUTATION = /* GraphQL */ `
  mutation DeleteRunner($id: ID!) {
    deleteRunner(id: $id) {
      success
      message
    }
  }
`;

export const USERS_QUERY = /* GraphQL */ `
  query Users {
    users {
      id
      username
      name
      role
      instanceAdmin
      disabled
      hasPassword
      ssoConnections {
        provider
        displayName
        enabled
        connectedAt
        lastUsedAt
      }
      email
      lastLogin
      createdAt
      updatedAt
    }
  }
`;

export const CREATE_USER_MUTATION = /* GraphQL */ `
  mutation CreateUser($input: CreateUserInput!) {
    createUser(input: $input) {
      id
    }
  }
`;

export const UPDATE_USER_MUTATION = /* GraphQL */ `
  mutation UpdateUser($id: ID!, $input: UpdateUserInput!) {
    updateUser(id: $id, input: $input) {
      id
    }
  }
`;

export const UPDATE_PROFILE_MUTATION = /* GraphQL */ `
  mutation UpdateProfile($input: UpdateProfileInput!) {
    updateProfile(input: $input) {
      success
      message
      username
      token
    }
  }
`;

export const DELETE_ACCOUNT_MUTATION = /* GraphQL */ `
  mutation DeleteAccount($currentPassword: String!) {
    deleteAccount(currentPassword: $currentPassword) {
      success
      message
    }
  }
`;

export const DISCONNECT_USER_SSO_MUTATION = /* GraphQL */ `
  mutation DisconnectUserSSO($userId: ID!, $provider: String) {
    disconnectUserSSO(userId: $userId, provider: $provider) {
      success
    }
  }
`;

export const DISCONNECT_SSO_MUTATION = /* GraphQL */ `
  mutation DisconnectSSO($currentPassword: String!, $provider: String) {
    disconnectSSO(currentPassword: $currentPassword, provider: $provider) {
      success
      message
    }
  }
`;

export const SET_ALLOW_REGISTRATION_MUTATION = /* GraphQL */ `
  mutation SetAllowRegistration($allowed: Boolean!) {
    setAllowRegistration(allowed: $allowed) {
      success
      message
    }
  }
`;

export const UPDATE_PASSWORD_MUTATION = /* GraphQL */ `
  mutation UpdatePassword($input: UpdatePasswordInput!) {
    updatePassword(input: $input) {
      success
      message
    }
  }
`;

export const CONTAINER_DETAILS_QUERY = /* GraphQL */ `
  query ContainerDetails($containerId: ID!, $runnerId: ID!) {
    containerDetails(containerId: $containerId, runnerId: $runnerId)
  }
`;

export const CONTAINERS_QUERY = /* GraphQL */ `
  query Containers {
    containerGroup {
      standalone {
        items {
          id
          dockerContainerId
          name
          imageName
          imageRepo
          status
          state
          stackName
          endpointId
          currentDigest
          imageCreatedDate
          usesNetworkMode
          providesNetwork
          lastSeen
          createdAt
          source {
            ... on Runner {
              id
              name
              url
              type
            }
          }
          imageInfo {
            registry
            provider
            namespace
            repository
            currentTag
            currentVersion
            currentDigest
            latestTag
            latestVersion
            latestDigest
            hasUpdate
            noDigest
            registryPending
            latestPublishDate
            lastChecked
          }
        }
        totalCount
      }
      stacks {
        id
        name
        endpointId
        source {
          ... on Runner {
            id
            name
            type
          }
        }
        containers {
          items {
            id
            dockerContainerId
            name
            imageName
            imageRepo
            status
            state
            stackName
            endpointId
            currentDigest
            imageCreatedDate
            usesNetworkMode
            providesNetwork
            lastSeen
            createdAt
            source {
              ... on Runner {
                id
                name
                url
                type
              }
            }
            imageInfo {
              registry
              provider
              namespace
              repository
              currentTag
              currentVersion
              currentDigest
              latestTag
              latestVersion
              latestDigest
              hasUpdate
              noDigest
              registryPending
              latestPublishDate
              lastChecked
            }
          }
          totalCount
        }
      }
      runners {
        id
        name
        url
        type
        enabled
        version
        dockerEnabled
        lastHeartbeat
        healthStatus
      }
      stats {
        totalContainers
        containersWithUpdates
        totalRunners
        totalTrackedApps
        trackedAppsWithUpdates
        unusedImagesCount
      }
      unusedImagesCount
    }
  }
`;

export const TRACKED_APPS_QUERY = /* GraphQL */ `
  query TrackedApps {
    trackedApps {
      id
      name
      imageName
      githubRepo
      sourceType
      currentVersion
      currentDigest
      latestVersion
      latestDigest
      hasUpdate
      currentVersionPublishDate
      latestVersionPublishDate
      lastChecked
      # The edit form's token selector pre-selects from this. Without it the
      # modal always opened showing "None", and submitting that cleared an
      # association the user never touched.
      repositoryTokenId
      createdAt
      updatedAt
    }
  }
`;

export const INTENTS_QUERY = /* GraphQL */ `
  query Intents {
    intents {
      id
      name
      description
      enabled
      appPolicy
      matchContainers
      matchImages
      matchSources
      matchStacks
      matchRegistries
      excludeContainers
      excludeImages
      excludeStacks
      excludeRegistries
      scheduleType
      scheduleCron
      scheduleTimezone
      maxConcurrent
      dryRun
      sequentialDelaySec
      lastEvaluatedAt
      createdAt
      updatedAt
    }
  }
`;

export const DISCORD_WEBHOOKS_QUERY = /* GraphQL */ `
  query DiscordWebhooks {
    discordWebhooks {
      id
      maskedUrl
      serverName
      channelName
      enabled
      avatarUrl
      guildId
      channelId
      createdAt
      updatedAt
    }
  }
`;

export const BATCH_CONFIGS_QUERY = /* GraphQL */ `
  query BatchConfigs {
    batchConfigs {
      jobType
      enabled
      intervalMinutes
    }
  }
`;

export const BATCH_RUNS_QUERY = /* GraphQL */ `
  query BatchRuns($jobType: BatchJobType, $first: Int, $after: String) {
    batchRuns(jobType: $jobType, first: $first, after: $after) {
      items {
        id
        jobType
        status
        queuedAt
        startedAt
        completedAt
        durationMs
        containersChecked
        containersUpdated
        errorMessage
        logs
        isManual
      }
      totalCount
      pageInfo {
        hasNextPage
        hasPreviousPage
        startCursor
        endCursor
      }
    }
  }
`;

export const BATCH_RUN_QUERY = /* GraphQL */ `
  query BatchRun($id: ID!) {
    batchRun(id: $id) {
      id
      jobType
      status
      queuedAt
      startedAt
      completedAt
      durationMs
      containersChecked
      containersUpdated
      errorMessage
      logs
      isManual
    }
  }
`;

export const UPGRADE_HISTORY_QUERY = /* GraphQL */ `
  query UpgradeHistory($first: Int, $after: String, $filter: UpgradeHistoryFilterInput) {
    upgradeHistory(first: $first, after: $after, filter: $filter) {
      items {
        id
        dockerContainerId
        containerName
        endpointId
        oldImage
        newImage
        oldDigest
        newDigest
        oldVersion
        newVersion
        imageRepo
        registry
        namespace
        repository
        status
        errorMessage
        upgradeDurationMs
        intentId
        performedBy {
          id
          username
        }
        createdAt
        source {
          ... on Runner {
            id
            name
            url
            type
          }
        }
      }
      totalCount
      pageInfo {
        hasNextPage
        hasPreviousPage
        startCursor
        endCursor
      }
    }
  }
`;

export const UNUSED_IMAGES_QUERY = /* GraphQL */ `
  query UnusedImages {
    unusedImages {
      id
      repoTags
      size
      created
      sourceUrl
      endpointId
      sourceName
      runnerId
    }
  }
`;

// --- Mutations ---

export const UPDATE_USER_PREFERENCES_MUTATION = /* GraphQL */ `
  mutation UpdateUserPreferences($input: UpdateUserPreferencesInput!) {
    updateUserPreferences(input: $input) {
      success
      message
    }
  }
`;

export const CREATE_TRACKED_APP_MUTATION = /* GraphQL */ `
  mutation CreateTrackedApp($input: CreateTrackedAppInput!) {
    createTrackedApp(input: $input) {
      id
      name
      imageName
      githubRepo
      sourceType
      currentVersion
      latestVersion
      hasUpdate
      lastChecked
      createdAt
      updatedAt
    }
  }
`;

export const UPDATE_TRACKED_APP_MUTATION = /* GraphQL */ `
  mutation UpdateTrackedApp($id: ID!, $input: UpdateTrackedAppInput!) {
    updateTrackedApp(id: $id, input: $input) {
      id
      name
      imageName
      githubRepo
      sourceType
      currentVersion
      latestVersion
      hasUpdate
      lastChecked
      createdAt
      updatedAt
    }
  }
`;

export const DELETE_TRACKED_APP_MUTATION = /* GraphQL */ `
  mutation DeleteTrackedApp($id: ID!) {
    deleteTrackedApp(id: $id) {
      success
      message
    }
  }
`;

export const CREATE_INTENT_MUTATION = /* GraphQL */ `
  mutation CreateIntent($input: CreateIntentInput!) {
    createIntent(input: $input) {
      id
      name
      description
      enabled
      appPolicy
      matchContainers
      matchImages
      matchSources
      matchStacks
      matchRegistries
      excludeContainers
      excludeImages
      excludeStacks
      excludeRegistries
      scheduleType
      scheduleCron
      scheduleTimezone
      maxConcurrent
      dryRun
      sequentialDelaySec
      createdAt
      updatedAt
    }
  }
`;

export const UPDATE_INTENT_MUTATION = /* GraphQL */ `
  mutation UpdateIntent($id: ID!, $input: UpdateIntentInput!) {
    updateIntent(id: $id, input: $input) {
      id
      name
      description
      enabled
      appPolicy
      matchContainers
      matchImages
      matchSources
      matchStacks
      matchRegistries
      excludeContainers
      excludeImages
      excludeStacks
      excludeRegistries
      scheduleType
      scheduleCron
      scheduleTimezone
      maxConcurrent
      dryRun
      sequentialDelaySec
      createdAt
      updatedAt
    }
  }
`;

export const DELETE_INTENT_MUTATION = /* GraphQL */ `
  mutation DeleteIntent($id: ID!) {
    deleteIntent(id: $id) {
      success
      message
    }
  }
`;

export const CREATE_DISCORD_WEBHOOK_MUTATION = /* GraphQL */ `
  mutation CreateDiscordWebhook($input: CreateDiscordWebhookInput!) {
    createDiscordWebhook(input: $input) {
      id
      maskedUrl
      serverName
      channelName
      enabled
      createdAt
      updatedAt
    }
  }
`;

export const UPDATE_DISCORD_WEBHOOK_MUTATION = /* GraphQL */ `
  mutation UpdateDiscordWebhook($id: ID!, $input: UpdateDiscordWebhookInput!) {
    updateDiscordWebhook(id: $id, input: $input) {
      id
      maskedUrl
      serverName
      channelName
      enabled
      createdAt
      updatedAt
    }
  }
`;

export const DELETE_DISCORD_WEBHOOK_MUTATION = /* GraphQL */ `
  mutation DeleteDiscordWebhook($id: ID!) {
    deleteDiscordWebhook(id: $id) {
      success
      message
    }
  }
`;

export const TEST_DISCORD_WEBHOOK_MUTATION = /* GraphQL */ `
  mutation TestDiscordWebhook($id: ID!) {
    testDiscordWebhook(id: $id) {
      success
      message
    }
  }
`;

export const TEST_DISCORD_WEBHOOK_URL_MUTATION = /* GraphQL */ `
  mutation TestDiscordWebhookUrl($webhookUrl: String!) {
    testDiscordWebhookUrl(webhookUrl: $webhookUrl) {
      success
      message
    }
  }
`;

export const DISCORD_WEBHOOK_INFO_QUERY = /* GraphQL */ `
  query DiscordWebhookInfo($webhookUrl: String!) {
    discordWebhookInfo(webhookUrl: $webhookUrl) {
      name
      channelId
      guildId
      avatar
    }
  }
`;

export const BATCH_LOG_LEVEL_QUERY = /* GraphQL */ `
  query BatchLogLevel {
    batchLogLevel
  }
`;

export const SET_BATCH_LOG_LEVEL_MUTATION = /* GraphQL */ `
  mutation SetBatchLogLevel($logLevel: LogLevel!) {
    setBatchLogLevel(logLevel: $logLevel) {
      success
      message
    }
  }
`;

export const CREATE_BATCH_RUN_MUTATION = /* GraphQL */ `
  mutation CreateBatchRun($jobType: BatchJobType, $isManual: Boolean) {
    createBatchRun(jobType: $jobType, isManual: $isManual) {
      id
      status
      jobType
    }
  }
`;

export const UPDATE_BATCH_RUN_MUTATION = /* GraphQL */ `
  mutation UpdateBatchRun(
    $id: ID!
    $status: BatchRunStatus!
    $containersChecked: Int
    $containersUpdated: Int
    $errorMessage: String
    $logs: String
  ) {
    updateBatchRun(
      id: $id
      status: $status
      containersChecked: $containersChecked
      containersUpdated: $containersUpdated
      errorMessage: $errorMessage
      logs: $logs
    ) {
      success
      message
    }
  }
`;

export const UPDATE_BATCH_CONFIG_MUTATION = /* GraphQL */ `
  mutation UpdateBatchConfig($input: UpdateBatchConfigInput!) {
    updateBatchConfig(input: $input) {
      success
      message
    }
  }
`;

export const TRIGGER_BATCH_JOB_MUTATION = /* GraphQL */ `
  mutation TriggerBatchJob($jobType: BatchJobType, $idempotencyKey: String) {
    triggerBatchJob(jobType: $jobType, idempotencyKey: $idempotencyKey) {
      id
      jobType
      status
      startedAt
      isManual
    }
  }
`;

export const PULL_CONTAINERS_MUTATION = /* GraphQL */ `
  mutation PullContainers($runnerId: ID) {
    pullContainers(runnerId: $runnerId) {
      id
      type
      status
      message
      queuedAt
    }
  }
`;

export const UPGRADE_CONTAINER_MUTATION = /* GraphQL */ `
  mutation UpgradeContainer($input: UpgradeContainerInput!) {
    upgradeContainer(input: $input) {
      id
      type
      status
      message
      queuedAt
    }
  }
`;

export const DELETE_IMAGES_MUTATION = /* GraphQL */ `
  mutation DeleteImages($images: [DeleteImageInput!]!) {
    deleteImages(images: $images) {
      success
      deleted
      results {
        id
        runnerId
        success
        error
      }
      errors {
        id
        runnerId
        success
        error
      }
    }
  }
`;

export const REGISTER_MUTATION = /* GraphQL */ `
  mutation Register($input: RegisterInput!) {
    register(input: $input) {
      token
      refreshToken
      user {
        id
        username
        role
        passwordChanged
      }
    }
  }
`;

export const TRIGGER_INTENT_MUTATION = /* GraphQL */ `
  mutation TriggerIntent($id: ID!) {
    triggerIntent(id: $id) {
      id
      intentId
      status
      triggerType
      containersMatched
      containersUpgraded
      containersFailed
      containersSkipped
      errorMessage
      queuedAt
      startedAt
      completedAt
      durationMs
    }
  }
`;

export const INTENT_EXECUTIONS_QUERY = /* GraphQL */ `
  query IntentExecutions($intentId: ID, $first: Int) {
    intentExecutions(intentId: $intentId, first: $first) {
      items {
        id
        appReport
        intentId
        status
        triggerType
        containersMatched
        containersUpgraded
        containersFailed
        containersSkipped
        errorMessage
        queuedAt
        startedAt
        completedAt
        durationMs
        intent {
          name
        }
      }
      totalCount
    }
  }
`;

export const INTENT_EXECUTION_QUERY = /* GraphQL */ `
  query IntentExecution($id: ID!) {
    intentExecution(id: $id) {
      id
      appReport
      intentId
      status
      triggerType
      containersMatched
      containersUpgraded
      containersFailed
      containersSkipped
      errorMessage
      queuedAt
      startedAt
      completedAt
      durationMs
      intent {
        name
      }
      containers {
        items {
          id
          executionId
          dockerContainerId
          containerName
          imageName
          sourceInstanceId
          runnerId
          status
          oldImage
          newImage
          oldDigest
          newDigest
          errorMessage
          durationMs
          createdAt
        }
      }
    }
  }
`;

export const DRY_RUN_INTENT_MUTATION = /* GraphQL */ `
  mutation DryRunIntent($id: ID!) {
    dryRunIntent(id: $id) {
      id
      appReport
      intentId
      status
      containersMatched
      containersUpgraded
      containersFailed
      containersSkipped
      startedAt
      completedAt
      durationMs
    }
  }
`;

export const LOGS_QUERY = /* GraphQL */ `
  query Logs($lines: Int, $offset: Int) {
    logs(lines: $lines, offset: $offset) {
      logs
      fileSize
      rotated
    }
  }
`;

export const UPLOAD_AVATAR_MUTATION = /* GraphQL */ `
  mutation UploadAvatar($file: Upload!) {
    uploadAvatar(file: $file) {
      success
      message
    }
  }
`;

export const DELETE_AVATAR_MUTATION = /* GraphQL */ `
  mutation DeleteAvatar {
    deleteAvatar {
      success
      message
    }
  }
`;

export const REPOSITORY_TOKENS_QUERY = /* GraphQL */ `
  query RepositoryTokens {
    repositoryTokens {
      id
      provider
      maskedToken
      createdAt
      updatedAt
    }
  }
`;

export const SAVE_REPOSITORY_TOKEN_MUTATION = /* GraphQL */ `
  mutation SaveRepositoryToken($input: CreateRepositoryTokenInput!) {
    saveRepositoryToken(input: $input) {
      id
      provider
      maskedToken
    }
  }
`;

export const DELETE_REPOSITORY_TOKEN_MUTATION = /* GraphQL */ `
  mutation DeleteRepositoryToken($id: ID!) {
    deleteRepositoryToken(id: $id) {
      success
      message
    }
  }
`;

export const VERSION_QUERY = /* GraphQL */ `
  query AppVersion {
    version {
      version
      environment
      isDevBuild
    }
  }
`;

export const LATEST_RELEASE_QUERY = /* GraphQL */ `
  query LatestRelease {
    latestRelease {
      tagName
      publishedAt
      htmlUrl
    }
  }
`;

export const CHECK_TRACKED_APP_UPDATE_MUTATION = /* GraphQL */ `
  mutation CheckTrackedAppUpdate($id: ID!) {
    checkTrackedAppUpdate(id: $id) {
      success
      hasUpdate
      currentVersion
      latestVersion
    }
  }
`;

export const CHECK_TRACKED_APP_UPDATES_MUTATION = /* GraphQL */ `
  mutation CheckTrackedAppUpdates {
    checkTrackedAppUpdates {
      success
      checked
      updated
    }
  }
`;

export const CLEAR_TRACKED_APP_CACHE_MUTATION = /* GraphQL */ `
  mutation ClearTrackedAppCache {
    clearTrackedAppCache {
      success
      message
    }
  }
`;

export const BATCH_JOB_PROGRESS_SUBSCRIPTION = /* GraphQL */ `
  subscription BatchJobProgress {
    batchJobProgress {
      id
      status
      jobType
      completedAt
    }
  }
`;

export const INTENT_EXECUTION_PROGRESS_SUBSCRIPTION = /* GraphQL */ `
  subscription IntentExecutionProgress {
    intentExecutionProgress {
      id
      status
    }
  }
`;

export const CONTAINERS_UPDATED_SUBSCRIPTION = /* GraphQL */ `
  subscription ContainersUpdated {
    containersUpdated {
      sourceIds
      containerCount
    }
  }
`;

export const CONTAINER_UPGRADE_PROGRESS_SUBSCRIPTION = /* GraphQL */ `
  subscription ContainerUpgradeProgress {
    containerUpgradeProgress {
      operationId
      dockerContainerId
      containerName
      phase
      message
      progress
    }
  }
`;

export const DISALLOWED_CONTAINERS_QUERY = /* GraphQL */ `
  query DisallowedContainers {
    disallowedContainers {
      containers
      defaultPatterns
    }
  }
`;

export const SET_DISALLOWED_CONTAINERS_MUTATION = /* GraphQL */ `
  mutation SetDisallowedContainers($containers: [String!]!) {
    setDisallowedContainers(containers: $containers) {
      containers
      defaultPatterns
    }
  }
`;

export const DEBUG_ENDPOINTS_ENABLED_QUERY = /* GraphQL */ `
  query DebugEndpointsEnabled {
    debugEndpointsEnabled
  }
`;

export const SET_DEBUG_ENDPOINTS_ENABLED_MUTATION = /* GraphQL */ `
  mutation SetDebugEndpointsEnabled($enabled: Boolean!) {
    setDebugEndpointsEnabled(enabled: $enabled) {
      success
      message
    }
  }
`;

export const UPGRADE_HISTORY_STATS_QUERY = /* GraphQL */ `
  query UpgradeHistoryStats {
    upgradeHistoryStats {
      totalUpgrades
      successfulUpgrades
      failedUpgrades
      avgDurationMs
      firstUpgrade
      lastUpgrade
    }
  }
`;

export const TRACKED_APP_UPGRADE_HISTORY_QUERY = /* GraphQL */ `
  query TrackedAppUpgradeHistory($filter: TrackedAppHistoryFilterInput, $first: Int, $offset: Int) {
    trackedAppUpgradeHistory(filter: $filter, first: $first, offset: $offset) {
      id
      trackedAppId
      appName
      provider
      repository
      oldVersion
      newVersion
      oldTag
      newTag
      oldCommitSha
      newCommitSha
      releaseNotes
      status
      errorMessage
      upgradeDurationMs
      createdAt
    }
  }
`;

export const TRACKED_APP_UPGRADE_HISTORY_STATS_QUERY = /* GraphQL */ `
  query TrackedAppUpgradeHistoryStats {
    trackedAppUpgradeHistoryStats {
      totalUpgrades
      successfulUpgrades
      failedUpgrades
      avgDurationMs
      firstUpgrade
      lastUpgrade
      totalAppsUpgraded
    }
  }
`;

export const USER_STATS_QUERY = /* GraphQL */ `
  query GetUserStats($id: ID!) {
    user(id: $id) {
      id
      trackedAppCount
    }
  }
`;

export const DELETE_USER_MUTATION = /* GraphQL */ `
  mutation DeleteUser($userId: ID!) {
    deleteUser(userId: $userId) {
      success
      message
    }
  }
`;

export const USER_EXISTS_QUERY = /* GraphQL */ `
  query UserExists($username: String!) {
    userExists(username: $username)
  }
`;

export const TOKEN_ASSOCIATED_IMAGES_QUERY = /* GraphQL */ `
  query TokenAssociatedImages {
    repositoryTokens {
      id
      associatedImages {
        imageRepo
      }
    }
  }
`;

export const ASSOCIATE_IMAGES_MUTATION = /* GraphQL */ `
  mutation AssociateImages($tokenId: ID!, $input: AssociateImagesInput!) {
    associateImages(tokenId: $tokenId, input: $input) {
      success
      message
    }
  }
`;

export const SSO_PROVIDERS_QUERY = /* GraphQL */ `
  query SSOProviders {
    ssoProviders {
      id
      name
      displayName
      providerType
      clientId
      hasClientSecret
      issuerUrl
      scopes
      autoRegister
      defaultRole
      enabled
      connectedCount
      strandedCount
      passwordsWorkWithoutIt
      createdAt
      updatedAt
    }
  }
`;

export const SSO_SETTINGS_QUERY = /* GraphQL */ `
  query SSOSettings {
    ssoSettings {
      allowLocalLogin
      allowRegistration
    }
  }
`;

export const CREATE_SSO_PROVIDER_MUTATION = /* GraphQL */ `
  mutation CreateSSOProvider($input: CreateSSOProviderInput!) {
    createSSOProvider(input: $input) {
      success
      message
    }
  }
`;

export const UPDATE_SSO_PROVIDER_MUTATION = /* GraphQL */ `
  mutation UpdateSSOProvider($id: ID!, $input: UpdateSSOProviderInput!) {
    updateSSOProvider(id: $id, input: $input) {
      success
      message
    }
  }
`;

export const DELETE_SSO_PROVIDER_MUTATION = /* GraphQL */ `
  mutation DeleteSSOProvider($id: ID!) {
    deleteSSOProvider(id: $id) {
      success
      message
    }
  }
`;

export const TEST_SSO_PROVIDER_MUTATION = /* GraphQL */ `
  mutation TestSSOProvider($input: TestSSOProviderInput!) {
    testSSOProvider(input: $input) {
      works
      reason
    }
  }
`;

export const SET_SSO_SETTINGS_MUTATION = /* GraphQL */ `
  mutation SetSSOSettings($allowLocalLogin: Boolean!) {
    setSSOSettings(allowLocalLogin: $allowLocalLogin) {
      success
      message
    }
  }
`;

export const INTENT_PREVIEW_QUERY = /* GraphQL */ `
  query IntentPreview($id: ID!) {
    previewIntent(id: $id) {
      appReport
      intentId
      currentMatches {
        containerId
        containerName
        imageName
        stackName
        runnerId
        hasUpdate
      }
      excludedContainers {
        containerId
        containerName
        imageName
        stackName
        runnerId
        hasUpdate
        exclusionReason
      }
      nextExecutionPreview {
        containerId
        containerName
        imageName
        stackName
        status
      }
    }
  }
`;

export const RUNNER_EVENTS_QUERY = /* GraphQL */ `
  query RunnerEvents($runnerId: ID!, $first: Int, $offset: Int, $eventType: String) {
    runnerEvents(runnerId: $runnerId, first: $first, offset: $offset, eventType: $eventType) {
      items {
        id
        runnerId
        eventType
        message
        details
        createdAt
      }
      total
    }
  }
`;

export const RUNNER_LOGS_QUERY = /* GraphQL */ `
  query RunnerLogs($runnerId: ID!, $lines: Int) {
    runnerLogs(runnerId: $runnerId, lines: $lines) {
      lines
      count
      error
    }
  }
`;

export const RUNNER_HEALTH_MUTATION = /* GraphQL */ `
  mutation RunnerHealthCheck($runnerId: ID!) {
    runnerHealthCheck(runnerId: $runnerId) {
      online
      version
      dockerOk
      uptimeSeconds
      error
    }
  }
`;

export const RESTART_RUNNER_MUTATION = /* GraphQL */ `
  mutation RestartRunner($runnerId: ID!) {
    restartRunner(runnerId: $runnerId) {
      success
      message
    }
  }
`;

export const UPDATE_RUNNER_BINARY_MUTATION = /* GraphQL */ `
  mutation UpdateRunnerBinary($runnerId: ID!, $version: String) {
    updateRunnerBinary(runnerId: $runnerId, version: $version) {
      success
      message
    }
  }
`;

export const UNINSTALL_RUNNER_MUTATION = /* GraphQL */ `
  mutation UninstallRunner($runnerId: ID!) {
    uninstallRunner(runnerId: $runnerId) {
      success
      message
    }
  }
`;

// ── Bootstrap: first-user registration code + instance-admin import tokens ──

export const REGISTRATION_CODE_STATUS_QUERY = /* GraphQL */ `
  query RegistrationCodeStatus {
    registrationCodeStatus {
      requiresCode
      codeActive
    }
  }
`;

export const GENERATE_REGISTRATION_CODE_MUTATION = /* GraphQL */ `
  mutation GenerateRegistrationCode {
    generateRegistrationCode {
      success
      message
      error
    }
  }
`;

export const VERIFY_REGISTRATION_CODE_MUTATION = /* GraphQL */ `
  mutation VerifyRegistrationCode($code: String!) {
    verifyRegistrationCode(code: $code) {
      success
      message
      error
    }
  }
`;

export const GENERATE_INSTANCE_ADMIN_TOKEN_MUTATION = /* GraphQL */ `
  mutation GenerateInstanceAdminToken($username: String!) {
    generateInstanceAdminToken(username: $username) {
      success
      message
      error
    }
  }
`;

export const REGENERATE_INSTANCE_ADMIN_TOKEN_MUTATION = /* GraphQL */ `
  mutation RegenerateInstanceAdminToken($username: String!) {
    regenerateInstanceAdminToken(username: $username) {
      success
      message
      error
    }
  }
`;

export const VERIFY_INSTANCE_ADMIN_TOKEN_MUTATION = /* GraphQL */ `
  mutation VerifyInstanceAdminToken($username: String!, $token: String!) {
    verifyInstanceAdminToken(username: $username, token: $token) {
      success
      message
      error
    }
  }
`;

// Developer-mode data viewer (legacy GET/DELETE /api/containers/data).
// Entry and record shapes are opaque JSON because the viewer renders raw records.
export const CONTAINER_DATA_QUERY = /* GraphQL */ `
  query ContainerData {
    containerData {
      success
      entries
      rawDatabaseRecords
      correlatedRecords
    }
  }
`;

export const CLEAR_CONTAINER_DATA_MUTATION = /* GraphQL */ `
  mutation ClearContainerData {
    clearContainerData {
      success
      message
    }
  }
`;

export const PREVIEW_APP_INTENT_QUERY = /* GraphQL */ `
  query PreviewAppIntent($policy: JSON!) {
    previewAppIntent(policy: $policy)
  }
`;
