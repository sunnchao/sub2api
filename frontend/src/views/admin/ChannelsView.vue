<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="flex flex-col justify-between gap-4 lg:flex-row lg:items-start">
          <!-- Left: Search + Filters -->
          <div class="flex flex-1 flex-wrap items-center gap-3">
            <div class="relative w-full sm:w-64">
              <Icon
                name="search"
                size="md"
                class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-gray-500"
              />
              <input
                v-model="searchQuery"
                type="text"
                :placeholder="t('admin.channels.searchChannels', 'Search channels...')"
                class="input pl-10"
                @input="handleSearch"
              />
            </div>

            <Select
              v-model="filters.status"
              :options="statusFilterOptions"
              :placeholder="t('admin.channels.allStatus', 'All Status')"
              class="w-40"
              @change="loadChannels"
            />
          </div>

          <!-- Right: Actions -->
          <div class="flex w-full flex-shrink-0 flex-wrap items-center justify-end gap-3 lg:w-auto">
            <button
              @click="loadChannels"
              :disabled="loading"
              class="btn btn-secondary"
              :title="t('common.refresh', 'Refresh')"
            >
              <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button @click="openCreateDialog" class="btn btn-primary">
              <Icon name="plus" size="md" class="mr-2" />
              {{ t('admin.channels.createChannel', 'Create Channel') }}
            </button>
          </div>
        </div>
      </template>

      <template #table>
        <DataTable
          :columns="columns"
          :data="channels"
          :loading="loading"
          :server-side-sort="true"
          default-sort-key="created_at"
          default-sort-order="desc"
          @sort="handleSort"
        >
          <template #cell-name="{ value }">
            <span class="font-medium text-gray-900 dark:text-white">{{ value }}</span>
          </template>

          <template #cell-description="{ value }">
            <span class="text-sm text-gray-600 dark:text-gray-400">{{ value || '-' }}</span>
          </template>

          <template #cell-status="{ row }">
            <Toggle
              :modelValue="row.status === 'active'"
              @update:modelValue="toggleChannelStatus(row)"
            />
          </template>

          <template #cell-group_count="{ row }">
            <span
              class="inline-flex items-center rounded bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-800 dark:bg-dark-600 dark:text-gray-300"
            >
              {{ (row.group_ids || []).length }}
              {{ t('admin.channels.groupsUnit', 'groups') }}
            </span>
          </template>

          <template #cell-pricing_count="{ row }">
            <span
              class="inline-flex items-center rounded bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-800 dark:bg-dark-600 dark:text-gray-300"
            >
              {{ (row.model_pricing || []).length }}
              {{ t('admin.channels.pricingUnit', 'pricing rules') }}
            </span>
          </template>

          <template #cell-created_at="{ value }">
            <span class="text-sm text-gray-600 dark:text-gray-400">
              {{ formatDate(value) }}
            </span>
          </template>

          <template #cell-actions="{ row }">
            <div class="flex items-center gap-1">
              <button
                @click="openEditDialog(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
              >
                <Icon name="edit" size="sm" />
                <span class="text-xs">{{ t('common.edit', 'Edit') }}</span>
              </button>
              <button
                @click="handleDelete(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
              >
                <Icon name="trash" size="sm" />
                <span class="text-xs">{{ t('common.delete', 'Delete') }}</span>
              </button>
            </div>
          </template>

          <template #empty>
            <EmptyState
              :title="t('admin.channels.noChannelsYet', 'No Channels Yet')"
              :description="t('admin.channels.createFirstChannel', 'Create your first channel to manage model pricing')"
              :action-text="t('admin.channels.createChannel', 'Create Channel')"
              @action="openCreateDialog"
            />
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </TablePageLayout>

    <!-- Create/Edit Dialog -->
    <BaseDialog
      :show="showDialog"
      :title="editingChannel ? t('admin.channels.editChannel', 'Edit Channel') : t('admin.channels.createChannel', 'Create Channel')"
      width="extra-wide"
      :full-height="true"
      @close="closeDialog"
    >
      <div class="channel-dialog-body">
        <!-- Tab Bar -->
        <div class="flex flex-shrink-0 items-center overflow-x-auto border-b border-gray-200 dark:border-dark-700 -mx-4 sm:-mx-6 px-4 sm:px-6 -mt-3 sm:-mt-4">
          <!-- Basic Settings Tab -->
          <button
            type="button"
            @click="activeTab = 'basic'"
            class="channel-tab"
            :class="activeTab === 'basic' ? 'channel-tab-active' : 'channel-tab-inactive'"
          >
            {{ t('admin.channels.form.basicSettings') }}
          </button>
          <!-- Platform Tabs (only enabled) -->
          <button
            v-for="section in form.platforms.filter(s => s.enabled)"
            :key="section.platform"
            type="button"
            @click="activeTab = section.platform"
            class="channel-tab group"
            :class="activeTab === section.platform ? 'channel-tab-active' : 'channel-tab-inactive'"
          >
            <PlatformIcon :platform="section.platform" size="xs" :class="platformTextClass(section.platform)" />
            <span :class="platformTextClass(section.platform)">{{ t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform)) }}</span>
          </button>
        </div>

        <!-- Tab Content -->
        <form id="channel-form" @submit.prevent="handleSubmit" class="min-h-0 flex-1 overflow-y-auto overscroll-contain pt-4">
          <!-- Basic Settings Tab -->
          <div v-show="activeTab === 'basic'" class="space-y-5">
            <!-- Name -->
            <div>
              <label class="input-label">{{ t('admin.channels.form.name', 'Name') }} <span class="text-red-500">*</span></label>
              <input
                v-model="form.name"
                type="text"
                required
                class="input"
                :placeholder="t('admin.channels.form.namePlaceholder', 'Enter channel name')"
              />
            </div>

            <!-- Description -->
            <div>
              <label class="input-label">{{ t('admin.channels.form.description', 'Description') }}</label>
              <textarea
                v-model="form.description"
                rows="2"
                class="input"
                :placeholder="t('admin.channels.form.descriptionPlaceholder', 'Optional description')"
              ></textarea>
            </div>

            <!-- Status (edit only) -->
            <div v-if="editingChannel">
              <label class="input-label">{{ t('admin.channels.form.status', 'Status') }}</label>
              <Select v-model="form.status" :options="statusEditOptions" />
            </div>

            <!-- Model Restriction -->
            <div>
              <label class="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  v-model="form.restrict_models"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                />
                <span class="input-label mb-0">{{ t('admin.channels.form.restrictModels', 'Restrict Models') }}</span>
              </label>
              <p class="mt-1 ml-6 text-xs text-gray-400">
                {{ t('admin.channels.form.restrictModelsHint', 'When enabled, only models in the pricing list are allowed. Others will be rejected.') }}
              </p>
            </div>

            <!-- Expose actual response model to users -->
            <div>
              <label class="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  v-model="form.expose_response_model"
                  data-testid="channel-expose-response-model"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                />
                <span class="input-label mb-0">{{ t('admin.channels.form.exposeResponseModel', 'Show Actual Model to Users') }}</span>
              </label>
              <p class="mt-1 ml-6 text-xs text-gray-400">
                {{ t('admin.channels.form.exposeResponseModelHint') }}
              </p>
            </div>

            <!-- Billing Basis -->
            <div>
              <label class="input-label">{{ t('admin.channels.form.billingModelSource', 'Billing Basis') }}</label>
              <Select v-model="form.billing_model_source" :options="billingModelSourceOptions" />
              <p class="mt-1 text-xs text-gray-400">
                {{ t('admin.channels.form.billingModelSourceHint', 'Controls which model name is used for pricing lookup') }}
              </p>
            </div>

            <!-- Platform Management -->
            <div class="space-y-3">
              <label class="input-label mb-0">{{ t('admin.channels.form.platformConfig') }}</label>
              <div class="flex flex-wrap gap-2">
                <label
                  v-for="p in platformOrder"
                  :key="p"
                  class="inline-flex cursor-pointer items-center gap-1.5 rounded-md border px-3 py-1.5 text-sm transition-colors"
                  :class="activePlatforms.includes(p)
                    ? 'bg-primary-50 border-primary-300 dark:bg-primary-900/20 dark:border-primary-700'
                    : 'border-gray-200 hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-700'"
                >
                  <input
                    type="checkbox"
                    :checked="activePlatforms.includes(p)"
                    class="h-3.5 w-3.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                    @change="togglePlatform(p)"
                  />
                  <PlatformIcon :platform="p" size="xs" :class="platformTextClass(p)" />
                  <span :class="platformTextClass(p)">{{ t('admin.groups.platforms.' + p, catalogPlatformLabel(p)) }}</span>
                </label>
              </div>
            </div>

            <!-- Apply Pricing to Account Stats (toggle only in basic settings) -->
            <div class="border-t border-gray-200 pt-4 dark:border-dark-700">
              <div class="flex items-center justify-between">
                <div>
                  <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.applyPricingToAccountStats') }}
                  </label>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                    {{ t('admin.channels.form.applyPricingToAccountStatsDesc') }}
                  </p>
                </div>
                <Toggle
                  :modelValue="form.apply_pricing_to_account_stats"
                  @update:modelValue="form.apply_pricing_to_account_stats = $event"
                />
              </div>
            </div>
          </div>

          <!-- Platform Tab Content -->
          <div
            v-for="(section, sIdx) in form.platforms"
            :key="'tab-' + section.platform"
            v-show="section.enabled && activeTab === section.platform"
            class="space-y-4"
          >
            <!-- Platform Actions Bar (edit mode, persisted platforms only) -->
            <div
              v-if="editingChannel && persistedPlatforms.has(section.platform)"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-gray-200 bg-gray-50/70 px-3 py-2 dark:border-dark-600 dark:bg-dark-900/50"
            >
              <div class="flex items-center gap-2 text-xs">
                <PlatformIcon :platform="section.platform" size="xs" :class="platformTextClass(section.platform)" />
                <span class="font-medium" :class="platformTextClass(section.platform)">
                  {{ t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform)) }}
                </span>
              </div>
              <button
                type="button"
                data-testid="channel-migrate-platform-btn"
                :disabled="otherChannelsForMigration.length === 0"
                :title="otherChannelsForMigration.length === 0 ? t('admin.channels.form.migratePlatformNoTargetChannels') : undefined"
                class="inline-flex items-center gap-1.5 rounded-md border border-primary-300 bg-white px-2.5 py-1 text-xs font-medium text-primary-600 transition-colors hover:bg-primary-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-primary-700 dark:bg-dark-800 dark:text-primary-400 dark:hover:bg-primary-900/20"
                @click="openMigratePlatformDialog(section.platform)"
              >
                <Icon name="swap" size="xs" />
                <span>{{ t('admin.channels.form.migratePlatform') }}</span>
              </button>
            </div>

            <!-- Groups -->
            <div>
              <label class="input-label text-xs">
                {{ t('admin.channels.form.groups', 'Associated Groups') }} <span class="text-red-500">*</span>
                <span v-if="section.group_ids.length > 0" class="ml-1 font-normal text-gray-400">
                  ({{ t('admin.channels.form.selectedCount', { count: section.group_ids.length }) }})
                </span>
              </label>
              <div class="max-h-40 overflow-auto rounded-lg border border-gray-200 bg-gray-50 p-2 dark:border-dark-600 dark:bg-dark-900">
                <div v-if="groupsLoading" class="py-2 text-center text-xs text-gray-500">
                  {{ t('common.loading', 'Loading...') }}
                </div>
                <div v-else-if="getGroupsForPlatform(section.platform).length === 0" class="py-2 text-center text-xs text-gray-500">
                  {{ t('admin.channels.form.noGroupsAvailable', 'No groups available') }}
                </div>
                <div v-else class="flex flex-wrap gap-1">
                  <label
                    v-for="group in getGroupsForPlatform(section.platform)"
                    :key="group.id"
                    class="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-gray-200 px-2 py-1 text-xs transition-colors hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-700"
                    :class="[
                      section.group_ids.includes(group.id) ? 'bg-primary-50 border-primary-300 dark:bg-primary-900/20 dark:border-primary-700' : '',
                      isGroupInOtherChannel(group.id, section.platform) ? 'opacity-40' : ''
                    ]"
                  >
                    <input
                      type="checkbox"
                      :checked="section.group_ids.includes(group.id)"
                      :disabled="isGroupInOtherChannel(group.id, section.platform)"
                      class="h-3 w-3 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                      @change="toggleGroupInSection(sIdx, group.id)"
                    />
                    <span :class="['font-medium', platformTextClass(group.platform)]">{{ group.name }}</span>
                    <span
                      :class="['rounded-full px-1 py-0 text-[10px]', platformBadgeLightClass(group.platform)]"
                    >{{ group.rate_multiplier }}x</span>
                    <span class="text-[10px] text-gray-400">{{ group.account_count || 0 }}</span>
                    <span
                      v-if="isGroupInOtherChannel(group.id, section.platform)"
                      class="text-[10px] text-gray-400"
                    >{{ getGroupInOtherChannelLabel(group.id) }}</span>
                  </label>
                </div>
              </div>
            </div>

            <!-- Web Search Emulation (platform whitelist, hidden when global disabled) -->
            <div v-if="WEB_SEARCH_EMULATION_PLATFORMS.has(section.platform) && webSearchGlobalEnabled" class="border-t border-gray-200 pt-3 dark:border-dark-600">
              <div class="flex items-center justify-between">
                <div>
                  <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.webSearchEmulation') }}
                  </label>
                  <p class="mt-0.5 text-[11px] text-red-500 dark:text-red-400">
                    {{ t('admin.channels.form.webSearchEmulationHint') }}
                  </p>
                </div>
                <Toggle v-model="section.web_search_emulation" />
              </div>
            </div>

            <!-- Codex Image Generation Bridge (OpenAI only) -->
            <div v-if="section.platform === 'openai'" class="border-t border-gray-200 pt-3 dark:border-dark-600">
              <div class="flex items-center justify-between gap-4">
                <div>
                  <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.codexImageGenerationBridge') }}
                  </label>
                  <p class="mt-0.5 text-[11px] text-amber-600 dark:text-amber-400">
                    {{ t('admin.channels.form.codexImageGenerationBridgeHint') }}
                  </p>
                </div>
                <Toggle v-model="section.codex_image_generation_bridge" />
              </div>
            </div>

            <!-- Codex Video Read Bridge (OpenAI only) -->
            <div v-if="section.platform === 'openai'" class="border-t border-gray-200 pt-3 dark:border-dark-600">
              <div class="flex items-center justify-between gap-4">
                <div class="min-w-0">
                  <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.codexVideoReadBridge') }}
                  </label>
                  <p class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
                    {{ t('admin.channels.form.codexVideoReadBridgeHint') }}
                  </p>
                </div>
                <div class="w-36 flex-shrink-0">
                  <Select
                    v-model="section.codex_video_read_bridge"
                    data-testid="channel-codex-video-read-bridge-select"
                    :options="codexVideoReadBridgeOptions"
                  />
                </div>
              </div>
            </div>

            <!-- Bedrock CC Compatibility (Anthropic only) -->
            <div v-if="section.platform === 'anthropic'" class="border-t border-gray-200 pt-3 dark:border-dark-600">
              <div class="flex items-center justify-between gap-4">
                <div>
                  <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.bedrockCCCompat') }}
                  </label>
                  <p class="mt-0.5 text-[11px] text-amber-600 dark:text-amber-400">
                    {{ t('admin.channels.form.bedrockCCCompatHint') }}
                  </p>
                </div>
                <Toggle v-model="section.bedrock_cc_compat" />
              </div>
            </div>

            <!-- Model Mapping -->
            <div>
              <div class="mb-1 flex items-center justify-between">
                <label class="input-label text-xs mb-0">{{ t('admin.channels.form.modelMapping', 'Model Mapping') }}</label>
                <button type="button" @click="addMappingEntry(sIdx)" class="text-xs text-primary-600 hover:text-primary-700">
                  + {{ t('common.add', 'Add') }}
                </button>
              </div>
              <div
                v-if="Object.keys(section.model_mapping).length === 0"
                class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500"
              >
                {{ t('admin.channels.form.noMappingRules', 'No mapping rules. Click "Add" to create one.') }}
              </div>
              <div v-else class="space-y-1">
                <div
                  v-for="(_, srcModel) in section.model_mapping"
                  :key="srcModel"
                  class="flex items-center gap-2"
                >
                  <input
                    :value="srcModel"
                    type="text"
                    class="input flex-1 text-xs"
                    :class="platformTextClass(section.platform)"
                    :placeholder="t('admin.channels.form.mappingSource', 'Source model')"
                    @change="renameMappingKey(sIdx, srcModel, ($event.target as HTMLInputElement).value)"
                  />
                  <span class="text-gray-400 text-xs">→</span>
                  <input
                    :value="section.model_mapping[srcModel]"
                    type="text"
                    class="input flex-1 text-xs"
                    :class="platformTextClass(section.platform)"
                    :placeholder="t('admin.channels.form.mappingTarget', 'Target model')"
                    @input="section.model_mapping[srcModel] = ($event.target as HTMLInputElement).value"
                  />
                  <button
                    type="button"
                    @click="removeMappingEntry(sIdx, srcModel)"
                    class="rounded p-0.5 text-gray-400 hover:text-red-500"
                  >
                    <Icon name="trash" size="sm" />
                  </button>
                </div>
              </div>
            </div>

            <!-- Model Pricing -->
            <div>
              <div class="mb-1 flex items-center justify-between">
                <label class="input-label text-xs mb-0">{{ t('admin.channels.form.modelPricing', 'Model Pricing') }}</label>
                <div class="flex items-center gap-2">
                  <button
                    v-if="supportsPricingModelSync(section.platform)"
                    type="button"
                    @click="syncLatestModels(sIdx)"
                    :disabled="!!syncingPlatform"
                    class="text-xs text-gray-500 hover:text-primary-600 disabled:opacity-50"
                  >
                    {{ syncingPlatform === section.platform ? t('admin.channels.form.syncingModels') : t('admin.channels.form.syncLatestModels') }}
                  </button>
                  <button type="button" @click="addPricingEntry(sIdx)" class="text-xs text-primary-600 hover:text-primary-700">
                    + {{ t('common.add', 'Add') }}
                  </button>
                </div>
              </div>
              <div
                v-if="section.model_pricing.length === 0"
                class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500"
              >
                {{ t('admin.channels.form.noPricingRules', 'No pricing rules yet. Click "Add" to create one.') }}
              </div>
              <div v-else class="space-y-2">
                <PricingEntryCard
                  v-for="(entry, idx) in section.model_pricing"
                  :key="idx"
                  :entry="entry"
                  :platform="section.platform"
                  enable-time-pricing
                  enable-tier-multipliers
                  @update="updatePricingEntry(sIdx, idx, $event)"
                  @remove="removePricingEntry(sIdx, idx)"
                />
              </div>
            </div>

            <!-- Account Stats Pricing Rules (per-platform, always visible) -->
            <div class="mt-4 border-t border-gray-200 pt-4 dark:border-dark-700 space-y-3">
              <div class="flex items-center justify-between">
                <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.channels.form.accountStatsPricingRules') }}
                </h4>
                <button
                  type="button"
                  @click="addAccountStatsRule(sIdx)"
                  class="rounded-lg border border-primary-300 px-3 py-1 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:border-primary-600 dark:text-primary-400 dark:hover:bg-primary-900/20"
                >
                  + {{ t('admin.channels.form.addRule') }}
                </button>
              </div>

              <!-- Filter rules for this platform's groups -->
              <p
                v-if="section.account_stats_pricing_rules.length === 0"
                class="text-xs italic text-gray-400 dark:text-gray-500"
              >
                {{ t('admin.channels.form.noRulesConfigured') }}
              </p>

              <div
                v-for="(rule, ruleIndex) in section.account_stats_pricing_rules"
                :key="ruleIndex"
                class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-600"
              >
                <div class="flex items-center justify-between">
                  <input
                    v-model="rule.name"
                    :placeholder="t('admin.channels.form.ruleName')"
                    class="bg-transparent text-sm font-medium text-gray-700 placeholder-gray-400 outline-none dark:text-gray-300"
                  />
                  <button type="button" @click="removeAccountStatsRule(sIdx, ruleIndex)" class="text-xs text-red-500 hover:text-red-700">
                    {{ t('common.delete') }}
                  </button>
                </div>

                <div>
                  <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleGroups') }}</label>
                  <div class="mt-1 flex flex-wrap gap-1">
                    <label
                      v-for="gid in section.group_ids"
                      :key="gid"
                      class="inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors"
                      :class="rule.group_ids.includes(gid)
                        ? 'border-primary-300 bg-primary-50 dark:border-primary-700 dark:bg-primary-900/20'
                        : 'border-gray-200 hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-700'"
                    >
                      <input type="checkbox" :checked="rule.group_ids.includes(gid)" class="h-3 w-3 rounded border-gray-300 text-primary-600 focus:ring-primary-500" @change="rule.group_ids.includes(gid) ? rule.group_ids.splice(rule.group_ids.indexOf(gid), 1) : rule.group_ids.push(gid)" />
                      <span :class="['font-medium', platformTextClass(section.platform)]">{{ getGroupNameById(gid) }}</span>
                    </label>
                  </div>
                  <p v-if="section.group_ids.length === 0" class="mt-1 text-xs text-gray-400">
                    {{ t('admin.channels.form.noGroupsInChannel') }}
                  </p>
                </div>

                <div>
                  <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleAccounts') }}</label>
                  <!-- Selected account chips -->
                  <div class="mt-1 flex flex-wrap gap-1">
                    <span
                      v-for="accountId in rule.account_ids"
                      :key="accountId"
                      class="inline-flex items-center gap-1 rounded-md border border-primary-300 bg-primary-50 px-2 py-0.5 text-xs dark:border-primary-700 dark:bg-primary-900/20"
                    >
                      <span :class="['font-medium', platformTextClass(section.platform)]">{{ getRuleAccountLabel(accountId) }}</span>
                      <button type="button" @click="removeRuleAccount(rule, accountId)" class="text-gray-400 hover:text-red-500">
                        <Icon name="x" size="xs" />
                      </button>
                    </span>
                  </div>
                  <!-- Account search input -->
                  <div class="relative mt-1 rule-account-search-container">
                    <input
                      v-model="ruleAccountSearchKeyword[`${section.platform}-${ruleIndex}`]"
                      type="text"
                      class="input text-sm"
                      :placeholder="t('admin.channels.form.searchAccountPlaceholder')"
                      @input="onRuleAccountSearchInput(section.platform, ruleIndex)"
                      @focus="onRuleAccountSearchFocus(section.platform, ruleIndex)"
                    />
                    <!-- Search results dropdown -->
                    <div
                      v-if="showRuleAccountDropdown[`${section.platform}-${ruleIndex}`] && (ruleAccountSearchResults[`${section.platform}-${ruleIndex}`]?.length ?? 0) > 0"
                      class="absolute z-50 mt-1 max-h-48 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:border-dark-600 dark:bg-dark-800"
                    >
                      <button
                        v-for="account in ruleAccountSearchResults[`${section.platform}-${ruleIndex}`]"
                        :key="account.id"
                        type="button"
                        @click="selectRuleAccount(rule, account, section.platform, ruleIndex)"
                        class="w-full px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
                        :class="{ 'opacity-50': rule.account_ids.includes(account.id) }"
                        :disabled="rule.account_ids.includes(account.id)"
                      >
                        <span :class="platformTextClass(account.platform)">{{ account.name }}</span>
                        <span class="ml-2 text-xs text-gray-400">#{{ account.id }}</span>
                      </button>
                    </div>
                  </div>
                  <p class="mt-1 text-xs text-gray-400">
                    {{ t('admin.channels.form.ruleAccountsHint') }}
                  </p>
                </div>

                <div>
                  <div class="mb-1 flex items-center justify-between">
                    <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleModelPricing') }}</label>
                    <button type="button" @click="addRulePricingEntry(sIdx, ruleIndex)" class="text-xs text-primary-600 hover:text-primary-700">
                      + {{ t('common.add') }}
                    </button>
                  </div>
                  <div v-if="rule.pricing.length === 0" class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500">
                    {{ t('admin.channels.form.noPricingRules') }}
                  </div>
                  <div v-else class="space-y-2">
                    <PricingEntryCard
                      v-for="(entry, pIdx) in rule.pricing"
                      :key="pIdx"
                      :entry="entry"
                      :platform="section.platform"
                      @update="rule.pricing.splice(pIdx, 1, $event)"
                      @remove="removeRulePricingEntry(sIdx, ruleIndex, pIdx)"
                    />
                  </div>
                </div>
              </div>
            </div>

            <!-- Group Selling Pricing Rules -->
            <div class="mt-4 border-t border-gray-200 pt-4 dark:border-dark-700 space-y-3">
              <div class="flex items-center justify-between">
                <div>
                  <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
                    {{ t('admin.channels.form.groupSellingPricingRules') }}
                  </h4>
                  <p class="mt-0.5 text-xs text-gray-400 dark:text-gray-500">
                    {{ t('admin.channels.form.groupSellingRuleDesc') }}
                  </p>
                </div>
                <button
                  type="button"
                  @click="addGroupSellingRule(sIdx)"
                  class="rounded-lg border border-primary-300 px-3 py-1 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:border-primary-600 dark:text-primary-400 dark:hover:bg-primary-900/20 shrink-0 ml-3"
                >
                  + {{ t('admin.channels.form.addGroupSellingRule') }}
                </button>
              </div>

              <p
                v-if="section.group_selling_pricing_rules.length === 0"
                class="text-xs italic text-gray-400 dark:text-gray-500"
              >
                {{ t('admin.channels.form.noGroupSellingRules') }}
              </p>

              <div
                v-for="(rule, ruleIndex) in section.group_selling_pricing_rules"
                :key="ruleIndex"
                class="space-y-3 rounded-lg border border-primary-100 bg-primary-50/30 p-4 dark:border-primary-900/30 dark:bg-primary-900/10"
              >
                <div class="flex items-center justify-between">
                  <input
                    v-model="rule.name"
                    :placeholder="t('admin.channels.form.groupSellingRuleName')"
                    class="bg-transparent text-sm font-medium text-gray-700 placeholder-gray-400 outline-none dark:text-gray-300"
                  />
                  <button type="button" @click="removeGroupSellingRule(sIdx, ruleIndex)" class="text-xs text-red-500 hover:text-red-700">
                    {{ t('common.delete') }}
                  </button>
                </div>

                <div>
                  <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.groupSellingRuleGroups') }}</label>
                  <div class="mt-1 flex flex-wrap gap-1">
                    <label
                      v-for="gid in section.group_ids"
                      :key="gid"
                      class="inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors"
                      :class="rule.group_ids.includes(gid)
                        ? 'border-primary-300 bg-primary-50 dark:border-primary-700 dark:bg-primary-900/20'
                        : 'border-gray-200 hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-700'"
                    >
                      <input type="checkbox" :checked="rule.group_ids.includes(gid)" class="h-3 w-3 rounded border-gray-300 text-primary-600 focus:ring-primary-500" @change="rule.group_ids.includes(gid) ? rule.group_ids.splice(rule.group_ids.indexOf(gid), 1) : rule.group_ids.push(gid)" />
                      <span :class="['font-medium', platformTextClass(section.platform)]">{{ getGroupNameById(gid) }}</span>
                    </label>
                  </div>
                  <p v-if="section.group_ids.length === 0" class="mt-1 text-xs text-gray-400">
                    {{ t('admin.channels.form.noGroupsInChannel') }}
                  </p>
                </div>

                <!-- Pricing mode: one-click multiplier vs explicit per-model pricing -->
                <div class="flex flex-wrap items-center gap-4">
                  <span class="text-xs text-gray-500 dark:text-gray-400">
                    {{ t('admin.channels.form.groupSellingRuleMode') }}
                  </span>
                  <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs">
                    <input
                      v-model="rule.pricing_mode"
                      type="radio"
                      :name="`gsr-mode-${sIdx}-${ruleIndex}`"
                      value="multiplier"
                      class="text-primary-600"
                      @change="ensureGroupSellingMultiplier(rule)"
                    />
                    {{ t('admin.channels.form.groupSellingRuleModeMultiplier') }}
                  </label>
                  <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs">
                    <input
                      v-model="rule.pricing_mode"
                      type="radio"
                      :name="`gsr-mode-${sIdx}-${ruleIndex}`"
                      value="pricing"
                      class="text-primary-600"
                    />
                    {{ t('admin.channels.form.groupSellingRuleModePricing') }}
                  </label>
                </div>

                <!-- Rate multiplier relative to the channel's original model pricing -->
                <div v-if="rule.pricing_mode === 'multiplier'">
                  <label class="text-xs text-gray-500 dark:text-gray-400">
                    {{ t('admin.channels.form.groupSellingRuleMultiplier') }}
                  </label>
                  <input
                    v-model="rule.rate_multiplier"
                    type="number"
                    step="any"
                    min="0.000001"
                    class="input mt-1 w-40 text-sm"
                    data-testid="group-selling-rate-multiplier"
                    :placeholder="t('admin.channels.form.multiplierPlaceholder')"
                    :aria-invalid="!isPositiveNumber(rule.rate_multiplier)"
                  />
                  <p class="mt-1 text-xs text-gray-400">
                    {{ t('admin.channels.form.groupSellingRuleMultiplierHint') }}
                  </p>
                  <p v-if="!isPositiveNumber(rule.rate_multiplier)" role="alert" class="mt-1 text-xs text-red-500">
                    {{ t('admin.channels.form.groupSellingRuleMultiplierPositive') }}
                  </p>
                </div>

                <!-- Explicit per-model pricing entries -->
                <div v-else>
                  <div class="mb-1 flex items-center justify-between">
                    <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.groupSellingRulePricing') }}</label>
                    <button type="button" @click="addGroupSellingRulePricingEntry(sIdx, ruleIndex)" class="text-xs text-primary-600 hover:text-primary-700">
                      + {{ t('common.add') }}
                    </button>
                  </div>
                  <p class="mb-1 text-xs text-gray-400">
                    {{ t('admin.channels.form.groupSellingRulePricingHint') }}
                  </p>
                  <div v-if="rule.pricing.length === 0" class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500">
                    {{ t('admin.channels.form.noPricingRules') }}
                  </div>
                  <div v-else class="space-y-2">
                    <PricingEntryCard
                      v-for="(entry, pIdx) in rule.pricing"
                      :key="pIdx"
                      :entry="entry"
                      :platform="section.platform"
                      enable-tier-multipliers
                      enable-time-pricing
                      show-rate-multiplier
                      multiplier-only-pricing
                      @update="rule.pricing.splice(pIdx, 1, $event)"
                      @remove="removeGroupSellingRulePricingEntry(sIdx, ruleIndex, pIdx)"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </form>
      </div>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button @click="closeDialog" type="button" class="btn btn-secondary">
            {{ t('common.cancel', 'Cancel') }}
          </button>
          <button
            type="submit"
            form="channel-form"
            :disabled="submitting"
            class="btn btn-primary"
          >
            {{ submitting
              ? t('common.submitting', 'Submitting...')
              : editingChannel
                ? t('common.update', 'Update')
                : t('common.create', 'Create')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Migrate Platform Dialog -->
    <BaseDialog
      :show="showMigrateDialog"
      :title="t('admin.channels.form.migratePlatformTitle')"
      width="normal"
      @close="closeMigratePlatformDialog"
    >
      <div v-if="editingChannel && migratingPlatform" class="space-y-4">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{
            t('admin.channels.form.migratePlatformDesc', {
              source: editingChannel.name,
              platform: t('admin.groups.platforms.' + migratingPlatform, catalogPlatformLabel(migratingPlatform))
            })
          }}
        </p>

        <div>
          <label class="input-label">
            {{ t('admin.channels.form.migratePlatformTargetLabel') }} <span class="text-red-500">*</span>
          </label>
          <Select
            v-model="migrateTargetChannelId"
            data-testid="channel-migrate-target-select"
            :options="migrateTargetOptions"
            :placeholder="t('admin.channels.form.migratePlatformTargetPlaceholder')"
            :disabled="migrating || migrateTargetOptions.length === 0"
          />
          <p
            v-if="otherChannelsForMigration.length === 0"
            class="mt-1.5 text-xs text-gray-500 dark:text-gray-400"
          >
            {{ t('admin.channels.form.migratePlatformNoTargetChannels') }}
          </p>
          <p
            v-else-if="allMigrateTargetsConflicting"
            class="mt-1.5 text-xs text-amber-600 dark:text-amber-400"
          >
            {{
              t('admin.channels.form.migratePlatformAllTargetConflict', {
                platform: t('admin.groups.platforms.' + migratingPlatform, catalogPlatformLabel(migratingPlatform))
              })
            }}
          </p>
          <p
            v-else-if="selectedMigrateTargetHasConflict"
            role="alert"
            class="mt-1.5 text-xs text-red-500 dark:text-red-400"
          >
            {{
              t('admin.channels.form.migratePlatformTargetConflict', {
                platform: t('admin.groups.platforms.' + migratingPlatform, catalogPlatformLabel(migratingPlatform))
              })
            }}
          </p>
        </div>

        <div
          v-if="migratingPlatformHasCompositeGroup"
          class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-300"
        >
          {{ t('admin.channels.form.migratePlatformCompositeHint') }}
        </div>

        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.channels.form.migratePlatformUnsavedHint') }}
        </p>
      </div>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="migrating"
            @click="closeMigratePlatformDialog"
          >
            {{ t('common.cancel', 'Cancel') }}
          </button>
          <button
            type="button"
            data-testid="channel-migrate-platform-confirm"
            class="btn btn-primary"
            :disabled="!canConfirmMigratePlatform"
            @click="confirmMigratePlatform"
          >
            {{
              migrating
                ? t('admin.channels.form.migratePlatformMigrating')
                : t('admin.channels.form.migratePlatformConfirm')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Delete Confirmation -->
    <ConfirmDialog
      :show="showDeleteDialog"
      :title="t('admin.channels.deleteChannel', 'Delete Channel')"
      :message="deleteConfirmMessage"
      :confirm-text="t('common.delete', 'Delete')"
      :cancel-text="t('common.cancel', 'Cancel')"
      :danger="true"
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { adminAPI } from '@/api/admin'
import type { Channel, ChannelModelPricing, CreateChannelRequest, UpdateChannelRequest, AccountStatsPricingRule, GroupSellingPricingRule } from '@/api/admin/channels'
import type { PricingFormEntry } from '@/components/admin/channel/types'
import { apiIntervalsToForm, apiTimePricingToForm, createDefaultTimePricingForm, findModelConflict, formIntervalsToAPI, formPricingPricesToAPI, formReasoningEffortMultipliersToAPI, formTimePricingToAPI, isValidPositiveMultiplier, perTokenToMTok, toNullableNumber, validateIntervals, validateReasoningEffortMultipliers, validateTimePricing } from '@/components/admin/channel/types'
import type { AdminGroup, GroupPlatform } from '@/types'
import type { Column } from '@/components/common/types'
import { platformTextClass, platformBadgeLightClass, platformLabel as catalogPlatformLabel } from '@/utils/platformColors'
import { listPlatformIds, supportsPricingModelSync } from '@/constants/platformCatalog'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Toggle from '@/components/common/Toggle.vue'
import PricingEntryCard from '@/components/admin/channel/PricingEntryCard.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useKeyedDebouncedSearch } from '@/composables/useKeyedDebouncedSearch'

const { t } = useI18n()
const appStore = useAppStore()

// features_config key storing the concrete platforms explicitly enabled for composite groups on this channel.
const COMPOSITE_PLATFORMS_FEATURE_KEY = 'composite_platforms'

// Web Search global enabled state (loaded once on mount)
// Platforms that support the account-level Web Search emulation toggle
// (must stay in sync with the backend account-level whitelist in
// backend/internal/service/account.go webSearchEmulationPlatformEnabled).
// Both the rendering and the submit path use this set, so a platform added to
// the backend whitelist automatically becomes configurable here.
const WEB_SEARCH_EMULATION_PLATFORMS: ReadonlySet<string> = new Set([
  'anthropic',
  'openai',
  'command_code',
  'opencode_go',
  'minimax',
  'zhipu',
])

const webSearchGlobalEnabled = ref(false)
async function loadWebSearchGlobalState() {
  try {
    const cfg = await adminAPI.settings.getWebSearchEmulationConfig()
    webSearchGlobalEnabled.value = cfg?.enabled === true && (cfg?.providers?.length ?? 0) > 0
  } catch (err: unknown) {
    console.warn('Failed to load web search global state:', err)
    webSearchGlobalEnabled.value = false
  }
}

// ── Form-level pricing rule type (per-platform) ──
interface FormPricingRule {
  name: string
  group_ids: number[]
  account_ids: number[]
  pricing: PricingFormEntry[]
}

// ── Form-level group selling pricing rule ──
interface FormGroupSellingRule {
  name: string
  group_ids: number[]
  pricing_mode: 'multiplier' | 'pricing'
  rate_multiplier: string | null
  pricing: PricingFormEntry[]
}

// ── Platform Section type ──
type CodexVideoReadBridgeChannelMode = 'inherit' | 'enabled' | 'disabled'

interface PlatformSection {
  platform: GroupPlatform
  enabled: boolean
  collapsed: boolean
  group_ids: number[]
  model_mapping: Record<string, string>
  model_pricing: PricingFormEntry[]
  web_search_emulation: boolean
  codex_image_generation_bridge: boolean
  codex_video_read_bridge: CodexVideoReadBridgeChannelMode
  bedrock_cc_compat: boolean
  account_stats_pricing_rules: FormPricingRule[]
  group_selling_pricing_rules: FormGroupSellingRule[]
}

// ── Table columns ──
const columns = computed<Column[]>(() => [
  { key: 'name', label: t('admin.channels.columns.name', 'Name'), sortable: true },
  { key: 'description', label: t('admin.channels.columns.description', 'Description'), sortable: false },
  { key: 'status', label: t('admin.channels.columns.status', 'Status'), sortable: true },
  { key: 'group_count', label: t('admin.channels.columns.groups', 'Groups'), sortable: false },
  { key: 'pricing_count', label: t('admin.channels.columns.pricing', 'Pricing'), sortable: false },
  { key: 'created_at', label: t('admin.channels.columns.createdAt', 'Created'), sortable: true },
  { key: 'actions', label: t('admin.channels.columns.actions', 'Actions'), sortable: false }
])

const statusFilterOptions = computed(() => [
  { value: '', label: t('admin.channels.allStatus', 'All Status') },
  { value: 'active', label: t('admin.channels.statusActive', 'Active') },
  { value: 'disabled', label: t('admin.channels.statusDisabled', 'Disabled') }
])

const statusEditOptions = computed(() => [
  { value: 'active', label: t('admin.channels.statusActive', 'Active') },
  { value: 'disabled', label: t('admin.channels.statusDisabled', 'Disabled') }
])

const billingModelSourceOptions = computed(() => [
  { value: 'channel_mapped', label: t('admin.channels.form.billingModelSourceChannelMapped', 'Bill by channel-mapped model') },
  { value: 'requested', label: t('admin.channels.form.billingModelSourceRequested', 'Bill by requested model') },
  { value: 'upstream', label: t('admin.channels.form.billingModelSourceUpstream', 'Bill by final upstream model') },
  { value: 'response_model', label: t('admin.channels.form.billingModelSourceResponse', 'Bill by upstream response model') }
])

const codexVideoReadBridgeOptions = computed(() => [
  { value: 'inherit' as CodexVideoReadBridgeChannelMode, label: t('admin.channels.form.codexVideoReadBridgeInherit', 'Follow global') },
  { value: 'enabled' as CodexVideoReadBridgeChannelMode, label: t('admin.channels.form.codexVideoReadBridgeEnabled', 'Enable') },
  { value: 'disabled' as CodexVideoReadBridgeChannelMode, label: t('admin.channels.form.codexVideoReadBridgeDisabled', 'Disable') }
])

// ── State ──
const channels = ref<Channel[]>([])
const loading = ref(false)
const searchQuery = ref('')
const filters = reactive({ status: '' })
const pagination = reactive({
  page: 1,
  page_size: getPersistedPageSize(),
  total: 0
})
const sortState = reactive({
  sort_by: 'created_at',
  sort_order: 'desc' as 'asc' | 'desc'
})

// Dialog state
const showDialog = ref(false)
const editingChannel = ref<Channel | null>(null)
const persistedPlatforms = ref<Set<GroupPlatform>>(new Set())
const submitting = ref(false)
const showDeleteDialog = ref(false)
const deletingChannel = ref<Channel | null>(null)
const showMigrateDialog = ref(false)
const migratingPlatform = ref<GroupPlatform | null>(null)
const migrateTargetChannelId = ref<string>('')
const migrating = ref(false)
const activeTab = ref<string>('basic')

// Groups
const allGroups = ref<AdminGroup[]>([])
const groupsLoading = ref(false)

// All channels for group-conflict detection (independent of current page)
const allChannelsForConflict = ref<Channel[]>([])

// Form data
const form = reactive({
  name: '',
  description: '',
  status: 'active',
  restrict_models: false,
  expose_response_model: false,
  billing_model_source: 'channel_mapped' as string,
  platforms: [] as PlatformSection[],
  apply_pricing_to_account_stats: false,
})

let abortController: AbortController | null = null

// ── Platform config ──
// 平台清单中的全部具体平台（展示顺序）。
const platformOrder = computed<GroupPlatform[]>(() => listPlatformIds())
// Composite pricing/mapping may target every concrete schedulable provider.
const compositePlatforms = platformOrder

// ── Helpers ──
function formatDate(value: string): string {
  if (!value) return '-'
  return new Date(value).toLocaleDateString()
}

// ── Platform section helpers ──
const activePlatforms = computed(() => form.platforms.filter(s => s.enabled).map(s => s.platform))

function addPlatformSection(platform: GroupPlatform) {
  form.platforms.push({
    platform,
    enabled: true,
    collapsed: false,
    group_ids: [],
    model_mapping: {},
    model_pricing: [],
    web_search_emulation: false,
    codex_image_generation_bridge: false,
    codex_video_read_bridge: 'inherit',
    bedrock_cc_compat: false,
    account_stats_pricing_rules: [],
    group_selling_pricing_rules: [],
  })
}

function togglePlatform(platform: GroupPlatform) {
  const section = form.platforms.find(s => s.platform === platform)
  if (section) {
    section.enabled = !section.enabled
    if (!section.enabled && activeTab.value === platform) {
      activeTab.value = 'basic'
    }
  } else {
    addPlatformSection(platform)
  }
}

function getGroupsForPlatform(platform: GroupPlatform): AdminGroup[] {
  return allGroups.value.filter(
    g => g.platform === platform || (g.platform === 'composite' && compositePlatforms.value.includes(platform))
  )
}

// ── Group helpers ──
const groupPlatformLookup = computed(() => {
  const map = new Map<number, GroupPlatform>()
  for (const g of allGroups.value) {
    map.set(g.id, g.platform)
  }
  return map
})

function channelHasPlatformConflict(channel: Channel, platform: GroupPlatform): boolean {
  const groupMap = groupPlatformLookup.value
  let hasCompositeGroup = false
  for (const gid of channel.group_ids || []) {
    const p = groupMap.get(gid)
    if (p === platform) return true
    if (p === 'composite') hasCompositeGroup = true
  }
  for (const entry of channel.model_pricing || []) {
    if ((entry.platform || 'anthropic') === platform) return true
  }
  const mapping = (channel.model_mapping || {})[platform]
  if (mapping && Object.keys(mapping).length > 0) return true

  for (const rule of channel.account_stats_pricing_rules || []) {
    for (const gid of rule.group_ids || []) {
      if (groupMap.get(gid) === platform) return true
    }
    if ((rule.pricing?.[0]?.platform || '') === platform) return true
  }
  for (const rule of channel.group_selling_pricing_rules || []) {
    for (const gid of rule.group_ids || []) {
      if (groupMap.get(gid) === platform) return true
    }
    if ((rule.pricing?.[0]?.platform || '') === platform) return true
  }

  if (hasCompositeGroup) {
    const stored = parseStoredCompositePlatforms(channel)
    if (stored && stored.size > 0) {
      return stored.has(platform)
    }
    const fc = channel.features_config
    const ws = fc?.web_search_emulation as Record<string, unknown> | undefined
    if (ws?.[platform] === true) return true
    const img = fc?.codex_image_generation_bridge as Record<string, unknown> | undefined
    if (img?.[platform] === true) return true
    const video = fc?.codex_video_read_bridge
    if (platform === 'openai' && typeof video === 'boolean') return true
    if (video && typeof video === 'object' && typeof (video as Record<string, unknown>)[platform] === 'boolean') return true
    if (platform === 'anthropic' && fc?.bedrock_cc_compat === true) return true
  }
  return false
}

const otherChannelsForMigration = computed(() => {
  if (!editingChannel.value) return []
  return allChannelsForConflict.value.filter(ch => ch.id !== editingChannel.value!.id)
})

const migrateTargetOptions = computed(() => {
  const platform = migratingPlatform.value
  if (!platform) return []
  return otherChannelsForMigration.value.map(ch => {
    const hasConflict = channelHasPlatformConflict(ch, platform)
    return {
      value: String(ch.id),
      label: hasConflict
        ? `${ch.name} (${t('admin.channels.form.migratePlatformConflictTag')})`
        : ch.name,
      disabled: hasConflict
    }
  })
})

const allMigrateTargetsConflicting = computed(() =>
  migrateTargetOptions.value.length > 0 && migrateTargetOptions.value.every(opt => opt.disabled)
)

const selectedMigrateTargetChannel = computed(() => {
  const id = Number(migrateTargetChannelId.value)
  if (!Number.isFinite(id) || id <= 0) return null
  return otherChannelsForMigration.value.find(ch => ch.id === id) || null
})

const selectedMigrateTargetHasConflict = computed(() => {
  if (!selectedMigrateTargetChannel.value || !migratingPlatform.value) return false
  return channelHasPlatformConflict(selectedMigrateTargetChannel.value, migratingPlatform.value)
})

const migratingPlatformHasCompositeGroup = computed(() => {
  if (!migratingPlatform.value) return false
  const section = form.platforms.find(s => s.platform === migratingPlatform.value)
  if (!section) return false
  return section.group_ids.some(gid => groupPlatformLookup.value.get(gid) === 'composite')
})

const canConfirmMigratePlatform = computed(() =>
  !migrating.value &&
  !!editingChannel.value &&
  !!migratingPlatform.value &&
  !!selectedMigrateTargetChannel.value &&
  !selectedMigrateTargetHasConflict.value
)

const groupToChannelMap = computed(() => {
  const map = new Map<number, Channel>()
  for (const ch of allChannelsForConflict.value) {
    if (editingChannel.value && ch.id === editingChannel.value.id) continue
    for (const gid of ch.group_ids || []) {
      map.set(gid, ch)
    }
  }
  return map
})

function isGroupInOtherChannel(groupId: number, _platform: string): boolean {
  return groupToChannelMap.value.has(groupId)
}

function getGroupChannelName(groupId: number): string {
  return groupToChannelMap.value.get(groupId)?.name || ''
}

function getGroupInOtherChannelLabel(groupId: number): string {
  const name = getGroupChannelName(groupId)
  return t('admin.channels.form.inOtherChannel', { name }, `In "${name}"`)
}

const deleteConfirmMessage = computed(() => {
  const name = deletingChannel.value?.name || ''
  return t(
    'admin.channels.deleteConfirm',
    { name },
    `Are you sure you want to delete channel "${name}"? This action cannot be undone.`
  )
})

function toggleGroupInSection(sectionIdx: number, groupId: number) {
  const section = form.platforms[sectionIdx]
  const idx = section.group_ids.indexOf(groupId)
  if (idx >= 0) {
    section.group_ids.splice(idx, 1)
  } else {
    section.group_ids.push(groupId)
  }
}

// ── Pricing helpers ──
function addPricingEntry(sectionIdx: number) {
  form.platforms[sectionIdx].model_pricing.push({
    models: [],
    billing_mode: 'token',
    rate_multiplier: null,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_write_12h_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    image_cache_read_price: null,
    audio_input_price: null,
    audio_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: createDefaultTimePricingForm()
  })
}

const syncingPlatform = ref<string | null>(null)

async function syncLatestModels(sectionIdx: number) {
  const section = form.platforms[sectionIdx]
  if (!section || syncingPlatform.value || !supportsPricingModelSync(section.platform)) return
  const platform = section.platform
  syncingPlatform.value = platform
  try {
    const result = await adminAPI.channels.syncPricingModels(platform)
    // Collect all model names already present in this platform's pricing entries
    const existingModels = new Set<string>()
    for (const entry of section.model_pricing) {
      for (const m of entry.models) existingModels.add(m)
    }
    const newModels = result.models.filter(m => !existingModels.has(m))
    if (newModels.length === 0) {
      if (result.provider_available === false) {
        appStore.showWarning(t('admin.channels.form.syncModelsProviderUnavailable', { provider: result.provider || platform }))
      } else {
        appStore.showSuccess(t('admin.channels.form.syncModelsAlreadyUpToDate'))
      }
      return
    }
    // Add new models as a single new pricing entry (user fills in prices)
    section.model_pricing.push({
      models: newModels,
      billing_mode: 'token',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_write_1h_price: null,
      cache_write_12h_price: null,
      cache_read_price: null,
      fast_multiplier: null,
      flex_multiplier: null,
      ultrafast_multiplier: null,
      reasoning_effort_multipliers: null,
      image_input_price: null,
      image_output_price: null,
      image_cache_read_price: null,
      audio_input_price: null,
      audio_output_price: null,
      per_request_price: null,
      intervals: [],
      time_pricing: createDefaultTimePricingForm()
    })
    appStore.showSuccess(t('admin.channels.form.syncModelsSuccess', { count: newModels.length }))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.channels.form.syncModelsError')))
  } finally {
    syncingPlatform.value = null
  }
}

function updatePricingEntry(sectionIdx: number, idx: number, updated: PricingFormEntry) {
  form.platforms[sectionIdx].model_pricing.splice(idx, 1, updated)
}

function removePricingEntry(sectionIdx: number, idx: number) {
  form.platforms[sectionIdx].model_pricing.splice(idx, 1)
}

// ── Model Mapping helpers ──
function addMappingEntry(sectionIdx: number) {
  const mapping = form.platforms[sectionIdx].model_mapping
  let key = ''
  let i = 1
  while (key === '' || key in mapping) {
    key = `model-${i}`
    i++
  }
  mapping[key] = ''
}

function removeMappingEntry(sectionIdx: number, key: string) {
  delete form.platforms[sectionIdx].model_mapping[key]
}

function renameMappingKey(sectionIdx: number, oldKey: string, newKey: string) {
  newKey = newKey.trim()
  if (!newKey || newKey === oldKey) return
  const mapping = form.platforms[sectionIdx].model_mapping
  if (newKey in mapping) return
  const value = mapping[oldKey]
  delete mapping[oldKey]
  mapping[newKey] = value
}

// ── Account Stats Pricing helpers ──
function addAccountStatsRule(sectionIdx: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules.push({
    name: '',
    group_ids: [],
    account_ids: [],
    pricing: []
  })
}

function addRulePricingEntry(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules[ruleIndex].pricing.push({
    models: [],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_write_12h_price: null,
    cache_read_price: null,
    image_input_price: null,
    image_output_price: null,
    image_cache_read_price: null,
    audio_input_price: null,
    audio_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: createDefaultTimePricingForm()
  })
}

function removeAccountStatsRule(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules.splice(ruleIndex, 1)
  // Clear all search state since indices shift after removal
  ruleAccountSearchRunner.clearAll()
  clearAllRuleAccountSearchState()
}

function removeRulePricingEntry(sectionIdx: number, ruleIndex: number, pricingIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules[ruleIndex].pricing.splice(pricingIndex, 1)
}

function isPositiveNumber(value: number | string | null | undefined): boolean {
  if (value == null || value === '') return false
  const parsed = Number(value)
  return Number.isFinite(parsed) && parsed > 0
}

function hasGroupSellingEntryPrice(entry: PricingFormEntry): boolean {
  // 只填模型倍率即可：基准价来自渠道原「模型定价」（token 或按次/图片/视频），
  // 倍率在最终费用上叠乘。未填倍率的按次/图片价卡仍需显式价格或档位。
  if (isPositiveNumber(entry.rate_multiplier)) return true
  const prices = [entry, ...(entry.intervals ?? [])]
  if (entry.billing_mode !== 'token') {
    return prices.some(p => p.per_request_price != null && p.per_request_price !== '')
  }
  return prices.some(p => [
    p.input_price,
    p.output_price,
    p.cache_write_price,
    p.cache_write_1h_price,
    p.cache_write_12h_price,
    p.cache_read_price,
    p.image_input_price,
    p.image_output_price,
    p.image_cache_read_price,
    p.audio_input_price,
    p.audio_output_price,
  ].some(price => price != null && price !== ''))
}

function addGroupSellingRule(sectionIdx: number) {
  form.platforms[sectionIdx].group_selling_pricing_rules.push({
    name: '',
    group_ids: [],
    pricing_mode: 'pricing',
    rate_multiplier: null,
    pricing: [],
  })
}

function ensureGroupSellingMultiplier(rule: FormGroupSellingRule) {
  if (rule.rate_multiplier == null || rule.rate_multiplier === '') {
    rule.rate_multiplier = '1'
  }
}

function removeGroupSellingRule(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].group_selling_pricing_rules.splice(ruleIndex, 1)
}

function addGroupSellingRulePricingEntry(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].group_selling_pricing_rules[ruleIndex].pricing.push({
    models: [],
    billing_mode: 'token',
    rate_multiplier: null,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    image_cache_read_price: null,
    audio_input_price: null,
    audio_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: createDefaultTimePricingForm(),
  } as PricingFormEntry)
}

function removeGroupSellingRulePricingEntry(sectionIdx: number, ruleIndex: number, pricingIndex: number) {
  form.platforms[sectionIdx].group_selling_pricing_rules[ruleIndex].pricing.splice(pricingIndex, 1)
}

function getGroupNameById(groupId: number): string {
  const group = allGroups.value.find(g => g.id === groupId)
  return group ? group.name : `#${groupId}`
}

// ── Account search for pricing rules ──
interface SimpleAccount { id: number; name: string; platform: string }

const ruleAccountSearchKeyword = ref<Record<string, string>>({})
const ruleAccountSearchResults = ref<Record<string, SimpleAccount[]>>({})
const showRuleAccountDropdown = ref<Record<string, boolean>>({})
// Cache: account ID → name, populated when search results are selected
const ruleAccountNameCache = ref<Record<number, string>>({})

const ruleAccountSearchRunner = useKeyedDebouncedSearch<SimpleAccount[]>({
  delay: 300,
  search: async (keyword, { key, signal }) => {
    const platform = key.split('-')[0]
    const res = await adminAPI.accounts.list(1, 20, { platform, search: keyword }, { signal })
    return res.items.map(a => ({ id: a.id, name: a.name, platform: a.platform }))
  },
  onSuccess: (key, result) => { ruleAccountSearchResults.value[key] = result },
  onError: (key) => { ruleAccountSearchResults.value[key] = [] },
})

function onRuleAccountSearchInput(platform: string, ruleIndex: number) {
  const key = `${platform}-${ruleIndex}`
  showRuleAccountDropdown.value[key] = true
  ruleAccountSearchRunner.trigger(key, ruleAccountSearchKeyword.value[key] || '')
}

function onRuleAccountSearchFocus(platform: string, ruleIndex: number) {
  const key = `${platform}-${ruleIndex}`
  showRuleAccountDropdown.value[key] = true
  if (!ruleAccountSearchResults.value[key]?.length) {
    ruleAccountSearchRunner.trigger(key, ruleAccountSearchKeyword.value[key] || '')
  }
}

function selectRuleAccount(
  rule: { account_ids: number[] },
  account: SimpleAccount,
  platform: string,
  ruleIndex: number,
) {
  if (!rule.account_ids.includes(account.id)) {
    rule.account_ids.push(account.id)
    ruleAccountNameCache.value[account.id] = account.name
  }
  const key = `${platform}-${ruleIndex}`
  ruleAccountSearchKeyword.value[key] = ''
  showRuleAccountDropdown.value[key] = false
}

function removeRuleAccount(rule: { account_ids: number[] }, accountId: number) {
  const idx = rule.account_ids.indexOf(accountId)
  if (idx !== -1) rule.account_ids.splice(idx, 1)
}

function getRuleAccountLabel(accountId: number): string {
  const name = ruleAccountNameCache.value[accountId]
  return name ? `${name} #${accountId}` : `#${accountId}`
}

function handleRuleAccountClickOutside(event: MouseEvent) {
  const target = event.target as HTMLElement
  if (!target.closest('.rule-account-search-container')) {
    Object.keys(showRuleAccountDropdown.value).forEach(key => {
      showRuleAccountDropdown.value[key] = false
    })
  }
}

function clearAllRuleAccountSearchState() {
  ruleAccountSearchKeyword.value = {}
  ruleAccountSearchResults.value = {}
  showRuleAccountDropdown.value = {}
}

function accountStatsRulesToAPI(): AccountStatsPricingRule[] {
  const rules: AccountStatsPricingRule[] = []
  for (const section of form.platforms) {
    if (!section.enabled) continue
    for (const rule of section.account_stats_pricing_rules) {
      rules.push({
        name: rule.name,
        group_ids: rule.group_ids,
        account_ids: rule.account_ids,
        pricing: rule.pricing
          .filter(p => p.models.length > 0)
          .map(p => ({
            platform: section.platform,
            models: p.models,
            billing_mode: p.billing_mode,
            ...formPricingPricesToAPI(p),
            reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(p.reasoning_effort_multipliers),
            intervals: formIntervalsToAPI(p.intervals || [], p.billing_mode),
            time_pricing: null
          }))
      })
    }
  }
  return rules
}

function groupSellingRulesToAPI(): GroupSellingPricingRule[] {
  const rules: GroupSellingPricingRule[] = []
  for (const section of form.platforms) {
    if (!section.enabled) continue
    for (const rule of section.group_selling_pricing_rules) {
      const rateMultiplier = rule.pricing_mode === 'multiplier' && isPositiveNumber(rule.rate_multiplier)
        ? Number(rule.rate_multiplier)
        : null
      rules.push({
        name: rule.name,
        group_ids: rule.group_ids,
        rate_multiplier: rateMultiplier,
        pricing: rateMultiplier != null
          ? []
          : rule.pricing
              .filter(p => p.models.length > 0)
              .map(p => ({
                platform: section.platform,
                models: p.models,
                billing_mode: p.billing_mode,
                rate_multiplier: toNullableNumber(p.rate_multiplier),
                ...formPricingPricesToAPI(p),
                reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(p.reasoning_effort_multipliers),
                intervals: formIntervalsToAPI(p.intervals || [], p.billing_mode),
                time_pricing: p.billing_mode === 'token' ? formTimePricingToAPI(p.time_pricing) : null,
              })),
      })
    }
  }
  return rules
}

function distributeGroupSellingRulesToPlatforms(apiRules: GroupSellingPricingRule[]) {
  const groupPlatformMap = new Map<number, string>()
  for (const g of allGroups.value) {
    groupPlatformMap.set(g.id, g.platform)
  }
  for (const apiRule of apiRules) {
    const platforms = new Set<string>()
    for (const gid of apiRule.group_ids || []) {
      const p = groupPlatformMap.get(gid)
      if (p && p !== 'composite') platforms.add(p)
    }
    if (platforms.size === 0 && apiRule.pricing?.length > 0) {
      const p = apiRule.pricing[0].platform
      if (p) platforms.add(p)
    }
    const targetPlatform = platforms.size >= 1 ? [...platforms][0] : null
    let section = targetPlatform ? form.platforms.find(s => s.platform === targetPlatform) : undefined
    if (!section && (apiRule.group_ids || []).some(gid => groupPlatformMap.get(gid) === 'composite')) {
      section = form.platforms.find(
        s => s.enabled && (apiRule.group_ids || []).some(gid => s.group_ids.includes(gid))
      )
    }
    if (!section) continue
    const formRule: FormGroupSellingRule = {
      name: apiRule.name || '',
      group_ids: [...(apiRule.group_ids || [])],
      pricing_mode: apiRule.rate_multiplier != null ? 'multiplier' : 'pricing',
      rate_multiplier: apiRule.rate_multiplier != null ? String(apiRule.rate_multiplier) : null,
      pricing: (apiRule.pricing || []).map(p => ({
        models: [...(p.models || [])],
        billing_mode: p.billing_mode,
        rate_multiplier: p.rate_multiplier != null ? String(p.rate_multiplier) : null,
        input_price: perTokenToMTok(p.input_price),
        output_price: perTokenToMTok(p.output_price),
        cache_write_price: perTokenToMTok(p.cache_write_price),
        cache_write_1h_price: perTokenToMTok(p.cache_write_1h_price),
        cache_write_12h_price: perTokenToMTok(p.cache_write_12h_price),
        cache_read_price: perTokenToMTok(p.cache_read_price),
        reasoning_effort_multipliers: p.reasoning_effort_multipliers ? { ...p.reasoning_effort_multipliers } : null,
        image_input_price: perTokenToMTok(p.image_input_price),
        image_output_price: perTokenToMTok(p.image_output_price),
        image_cache_read_price: perTokenToMTok(p.image_cache_read_price ?? null),
        audio_input_price: perTokenToMTok(p.audio_input_price ?? null),
        audio_output_price: perTokenToMTok(p.audio_output_price ?? null),
        per_request_price: p.per_request_price,
        intervals: apiIntervalsToForm(p.intervals || []),
        time_pricing: apiTimePricingToForm(p.time_pricing),
      } as PricingFormEntry)),
    }
    section.group_selling_pricing_rules.push(formRule)
  }
}

function parseStoredCompositePlatforms(channel: Channel): Set<GroupPlatform> | null {
  const raw = channel.features_config?.[COMPOSITE_PLATFORMS_FEATURE_KEY]
  if (!Array.isArray(raw)) return null
  const allowed = new Set<GroupPlatform>(compositePlatforms.value)
  const result = new Set<GroupPlatform>()
  for (const item of raw) {
    if (typeof item === 'string' && allowed.has(item as GroupPlatform)) {
      result.add(item as GroupPlatform)
    }
  }
  return result
}

// ── Form ↔ API conversion ──
function formToAPI(): { group_ids: number[], model_pricing: ChannelModelPricing[], model_mapping: Record<string, Record<string, string>>, features_config: Record<string, unknown> } {
  const group_ids: number[] = []
  const model_pricing: ChannelModelPricing[] = []
  const model_mapping: Record<string, Record<string, string>> = {}
  // Preserve existing features_config fields not managed by the form
  const featuresConfig: Record<string, unknown> = editingChannel.value?.features_config
    ? { ...editingChannel.value.features_config }
    : {}
  const groupPlatformMap = new Map<number, GroupPlatform>()
  for (const g of allGroups.value) {
    groupPlatformMap.set(g.id, g.platform)
  }

  for (const section of form.platforms) {
    if (!section.enabled) continue
    group_ids.push(...section.group_ids)

    // Model mapping per platform
    if (Object.keys(section.model_mapping).length > 0) {
      model_mapping[section.platform] = { ...section.model_mapping }
    }

    // Model pricing with platform tag
    for (const entry of section.model_pricing) {
      if (entry.models.length === 0) continue
      model_pricing.push({
        platform: section.platform,
        models: entry.models,
        billing_mode: entry.billing_mode,
        ...formPricingPricesToAPI(entry),
        fast_multiplier: entry.billing_mode === 'token' ? toNullableNumber(entry.fast_multiplier) : null,
        flex_multiplier: entry.billing_mode === 'token' ? toNullableNumber(entry.flex_multiplier) : null,
        ultrafast_multiplier: entry.billing_mode === 'token' ? toNullableNumber(entry.ultrafast_multiplier) : null,
        reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(entry.reasoning_effort_multipliers),
        intervals: formIntervalsToAPI(entry.intervals || [], entry.billing_mode),
        time_pricing: entry.billing_mode === 'token' ? formTimePricingToAPI(entry.time_pricing) : null
      })
    }
  }
  const uniqueGroupIds = Array.from(new Set(group_ids))
  const hasCompositeGroup = uniqueGroupIds.some(gid => groupPlatformMap.get(gid) === 'composite')
  if (hasCompositeGroup) {
    featuresConfig[COMPOSITE_PLATFORMS_FEATURE_KEY] = platformOrder.value.filter(platform =>
      form.platforms.some(
        section =>
          section.enabled &&
          section.platform === platform &&
          section.group_ids.some(gid => groupPlatformMap.get(gid) === 'composite')
      )
    )
  } else {
    delete featuresConfig[COMPOSITE_PLATFORMS_FEATURE_KEY]
  }

  // Collect web_search_emulation（whitelist platforms only: the UI is the single
  // source of truth, so every whitelisted section is written explicitly — false
  // included — to avoid leaving a stale `true` behind for disabled sections）.
  const wsEmulation: Record<string, boolean> = {}
  for (const section of form.platforms) {
    if (!WEB_SEARCH_EMULATION_PLATFORMS.has(section.platform)) continue
    wsEmulation[section.platform] = section.enabled ? !!section.web_search_emulation : false
  }
  if (Object.keys(wsEmulation).length > 0) {
    featuresConfig.web_search_emulation = wsEmulation
  } else {
    delete featuresConfig.web_search_emulation
  }

  const codexImageGenerationBridge: Record<string, boolean> = {}
  for (const section of form.platforms) {
    if (!section.enabled) continue
    if (section.platform === 'openai') {
      codexImageGenerationBridge[section.platform] = !!section.codex_image_generation_bridge
    }
  }
  if (Object.keys(codexImageGenerationBridge).length > 0) {
    featuresConfig.codex_image_generation_bridge = codexImageGenerationBridge
  } else {
    delete featuresConfig.codex_image_generation_bridge
  }

  const codexVideoReadBridge: Record<string, boolean> = {}
  for (const section of form.platforms) {
    if (!section.enabled) continue
    if (section.platform === 'openai' && section.codex_video_read_bridge !== 'inherit') {
      codexVideoReadBridge[section.platform] = section.codex_video_read_bridge === 'enabled'
    }
  }
  if (Object.keys(codexVideoReadBridge).length > 0) {
    featuresConfig.codex_video_read_bridge = codexVideoReadBridge
  } else {
    delete featuresConfig.codex_video_read_bridge
  }

  // The backend reads a channel-level boolean; send false explicitly to clear it on update.
  featuresConfig.bedrock_cc_compat = form.platforms.some(
    section => section.enabled && section.platform === 'anthropic' && section.bedrock_cc_compat
  )
  // Channel-level boolean: lets users see the actual response model in usage records.
  featuresConfig.expose_response_model = !!form.expose_response_model

  return { group_ids: uniqueGroupIds, model_pricing, model_mapping, features_config: featuresConfig }
}

function apiToForm(channel: Channel): PlatformSection[] {
  // Build a map: groupID → platform
  const groupPlatformMap = new Map<number, GroupPlatform>()
  for (const g of allGroups.value) {
    groupPlatformMap.set(g.id, g.platform)
  }

  const concreteGroupPlatforms = new Set<GroupPlatform>()
  let hasCompositeGroup = false
  for (const gid of channel.group_ids || []) {
    const p = groupPlatformMap.get(gid)
    if (p === 'composite') {
      hasCompositeGroup = true
    } else if (p) {
      concreteGroupPlatforms.add(p)
    }
  }

  // Determine which platforms are active (concrete groups + pricing + mapping + rules + composite scope)
  const activePlatforms = new Set<GroupPlatform>(concreteGroupPlatforms)
  for (const p of channel.model_pricing || []) {
    activePlatforms.add((p.platform || 'anthropic') as GroupPlatform)
  }
  for (const p of Object.keys(channel.model_mapping || {})) {
    if (platformOrder.value.includes(p as GroupPlatform)) activePlatforms.add(p as GroupPlatform)
  }
  for (const rule of channel.account_stats_pricing_rules || []) {
    for (const gid of rule.group_ids || []) {
      const p = groupPlatformMap.get(gid)
      if (p && p !== 'composite') activePlatforms.add(p)
    }
    for (const p of rule.pricing || []) {
      if (p.platform) activePlatforms.add(p.platform as GroupPlatform)
    }
  }
  for (const rule of channel.group_selling_pricing_rules || []) {
    for (const gid of rule.group_ids || []) {
      const p = groupPlatformMap.get(gid)
      if (p && p !== 'composite') activePlatforms.add(p)
    }
    for (const p of rule.pricing || []) {
      if (p.platform) activePlatforms.add(p.platform as GroupPlatform)
    }
  }

  const storedCompositePlatforms = hasCompositeGroup ? parseStoredCompositePlatforms(channel) : null
  const hasStoredCompositePlatforms = storedCompositePlatforms !== null && storedCompositePlatforms.size > 0
  if (hasCompositeGroup) {
    if (hasStoredCompositePlatforms) {
      storedCompositePlatforms.forEach(platform => activePlatforms.add(platform))
    } else {
      // Legacy composite channel without stored composite_platforms: also recover platforms
      // that have explicit platform-scoped feature toggles enabled.
      const fc = channel.features_config
      const wsEmulationCfg = fc?.web_search_emulation as Record<string, unknown> | undefined
      if (wsEmulationCfg && typeof wsEmulationCfg === 'object') {
        for (const [platform, enabled] of Object.entries(wsEmulationCfg)) {
          if (enabled === true && platformOrder.value.includes(platform as GroupPlatform)) {
            activePlatforms.add(platform as GroupPlatform)
          }
        }
      }
      const codexImgCfg = fc?.codex_image_generation_bridge as Record<string, unknown> | undefined
      if (codexImgCfg && typeof codexImgCfg === 'object') {
        for (const [platform, enabled] of Object.entries(codexImgCfg)) {
          if (enabled === true && platformOrder.value.includes(platform as GroupPlatform)) {
            activePlatforms.add(platform as GroupPlatform)
          }
        }
      }
      const rawCodexVideoCfg = fc?.codex_video_read_bridge
      if (typeof rawCodexVideoCfg === 'boolean') {
        if (platformOrder.value.includes('openai')) activePlatforms.add('openai')
      } else if (rawCodexVideoCfg && typeof rawCodexVideoCfg === 'object') {
        for (const [platform, value] of Object.entries(rawCodexVideoCfg as Record<string, unknown>)) {
          if (typeof value === 'boolean' && platformOrder.value.includes(platform as GroupPlatform)) {
            activePlatforms.add(platform as GroupPlatform)
          }
        }
      }
      if (fc?.bedrock_cc_compat === true && platformOrder.value.includes('anthropic')) {
        activePlatforms.add('anthropic')
      }

      // Only expand to all composite platforms when a legacy channel has composite group(s)
      // and zero platform-scoped data, so its composite group remains visible until saved.
      if (activePlatforms.size === 0) {
        compositePlatforms.value.forEach(platform => activePlatforms.add(platform))
      }
    }
  }

  // Build sections in platform order
  const sections: PlatformSection[] = []
  for (const platform of platformOrder.value) {
    if (!activePlatforms.has(platform)) continue

    const hasOwnConcreteGroup = concreteGroupPlatforms.has(platform)
    const includeCompositeGroups =
      hasCompositeGroup &&
      compositePlatforms.value.includes(platform) &&
      (hasStoredCompositePlatforms
        ? storedCompositePlatforms.has(platform) || !hasOwnConcreteGroup
        : true)

    const groupIds = (channel.group_ids || []).filter(gid => {
      const groupPlatform = groupPlatformMap.get(gid)
      return groupPlatform === platform || (groupPlatform === 'composite' && includeCompositeGroups)
    })
    const mapping = (channel.model_mapping || {})[platform] || {}
    const pricing = (channel.model_pricing || [])
      .filter(p => (p.platform || 'anthropic') === platform)
      .map(p => ({
        models: p.models || [],
        billing_mode: p.billing_mode,
        input_price: perTokenToMTok(p.input_price),
        output_price: perTokenToMTok(p.output_price),
        cache_write_price: perTokenToMTok(p.cache_write_price),
        cache_write_1h_price: perTokenToMTok(p.cache_write_1h_price),
        cache_write_12h_price: perTokenToMTok(p.cache_write_12h_price),
        cache_read_price: perTokenToMTok(p.cache_read_price),
        fast_multiplier: p.fast_multiplier,
        flex_multiplier: p.flex_multiplier,
        ultrafast_multiplier: p.ultrafast_multiplier,
        reasoning_effort_multipliers: p.reasoning_effort_multipliers ? { ...p.reasoning_effort_multipliers } : null,
        image_input_price: perTokenToMTok(p.image_input_price),
        image_output_price: perTokenToMTok(p.image_output_price),
        image_cache_read_price: perTokenToMTok(p.image_cache_read_price ?? null),
        audio_input_price: perTokenToMTok(p.audio_input_price ?? null),
        audio_output_price: perTokenToMTok(p.audio_output_price ?? null),
        per_request_price: p.per_request_price,
        intervals: apiIntervalsToForm(p.intervals || []),
        time_pricing: apiTimePricingToForm(p.time_pricing)
      } as PricingFormEntry))

    // Read web_search_emulation from features_config
    const fc = channel.features_config
    const wsEmulation = fc?.web_search_emulation as Record<string, boolean> | undefined
    const webSearchEnabled = wsEmulation?.[platform] === true
    const codexImageGenerationBridge = fc?.codex_image_generation_bridge as Record<string, boolean> | undefined
    const codexImageGenerationBridgeEnabled = codexImageGenerationBridge?.[platform] === true
    const rawCodexVideoReadBridge = fc?.codex_video_read_bridge
    let codexVideoReadBridgeMode: CodexVideoReadBridgeChannelMode = 'inherit'
    if (typeof rawCodexVideoReadBridge === 'boolean') {
      codexVideoReadBridgeMode = rawCodexVideoReadBridge ? 'enabled' : 'disabled'
    } else if (rawCodexVideoReadBridge && typeof rawCodexVideoReadBridge === 'object') {
      const platformValue = (rawCodexVideoReadBridge as Record<string, unknown>)[platform]
      if (platformValue === true) {
        codexVideoReadBridgeMode = 'enabled'
      } else if (platformValue === false) {
        codexVideoReadBridgeMode = 'disabled'
      }
    }
    const bedrockCCCompatEnabled = fc?.bedrock_cc_compat === true

    sections.push({
      platform,
      enabled: true,
      collapsed: false,
      group_ids: groupIds,
      model_mapping: { ...mapping },
      model_pricing: pricing,
      web_search_emulation: webSearchEnabled,
      codex_image_generation_bridge: codexImageGenerationBridgeEnabled,
      codex_video_read_bridge: codexVideoReadBridgeMode,
      bedrock_cc_compat: bedrockCCCompatEnabled,
      account_stats_pricing_rules: [],
      group_selling_pricing_rules: [],
    })
  }

  return sections
}

// ── Load data ──
async function loadChannels() {
  if (abortController) abortController.abort()
  const ctrl = new AbortController()
  abortController = ctrl
  loading.value = true

  try {
    const response = await adminAPI.channels.list(pagination.page, pagination.page_size, {
      status: filters.status || undefined,
      search: searchQuery.value || undefined,
      sort_by: sortState.sort_by,
      sort_order: sortState.sort_order
    }, { signal: ctrl.signal })

    if (ctrl.signal.aborted || abortController !== ctrl) return
    channels.value = response.items || []
    pagination.total = response.total
  } catch (error: unknown) {
    const e = error as { name?: string; code?: string }
    if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED') return
    appStore.showError(extractApiErrorMessage(error, t('admin.channels.loadError', 'Failed to load channels')))
  } finally {
    if (abortController === ctrl) {
      loading.value = false
      abortController = null
    }
  }
}

async function loadGroups() {
  groupsLoading.value = true
  try {
    allGroups.value = await adminAPI.groups.getAll()
  } catch (error) {
    console.error('Error loading groups:', error)
  } finally {
    groupsLoading.value = false
  }
}

async function loadAllChannelsForConflict() {
  try {
    const response = await adminAPI.channels.list(1, 1000)
    allChannelsForConflict.value = response.items || []
  } catch (error) {
    // Fallback to current page data
    allChannelsForConflict.value = channels.value
  }
}

let searchTimeout: ReturnType<typeof setTimeout>
function handleSearch() {
  clearTimeout(searchTimeout)
  searchTimeout = setTimeout(() => {
    pagination.page = 1
    loadChannels()
  }, 300)
}

function handlePageChange(page: number) {
  pagination.page = page
  loadChannels()
}

function handlePageSizeChange(pageSize: number) {
  pagination.page_size = pageSize
  pagination.page = 1
  loadChannels()
}

function handleSort(key: string, order: 'asc' | 'desc') {
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  loadChannels()
}

// ── Dialog ──
function resetForm() {
  form.name = ''
  form.description = ''
  form.status = 'active'
  form.restrict_models = false
  form.expose_response_model = false
  form.billing_model_source = 'channel_mapped'
  form.platforms = []
  form.apply_pricing_to_account_stats = false
  activeTab.value = 'basic'
  ruleAccountSearchRunner.clearAll()
  clearAllRuleAccountSearchState()
  ruleAccountNameCache.value = {}
}

async function openCreateDialog() {
  editingChannel.value = null
  persistedPlatforms.value = new Set()
  resetForm()
  await Promise.all([loadGroups(), loadAllChannelsForConflict()])
  showDialog.value = true
}

async function openEditDialog(channel: Channel) {
  editingChannel.value = channel
  form.name = channel.name
  form.description = channel.description || ''
  form.status = channel.status
  form.restrict_models = channel.restrict_models || false
  form.expose_response_model = channel.features_config?.expose_response_model === true
  form.billing_model_source = channel.billing_model_source || 'channel_mapped'
  form.apply_pricing_to_account_stats = channel.apply_pricing_to_account_stats || false
  // Must load groups first so apiToForm can map groupID → platform
  await Promise.all([loadGroups(), loadAllChannelsForConflict()])
  const sections = apiToForm(channel)
  form.platforms = sections
  persistedPlatforms.value = new Set(sections.map(s => s.platform))

  // Distribute channel-level rules into per-platform sections
  distributeRulesToPlatforms(channel.account_stats_pricing_rules || [])
  distributeGroupSellingRulesToPlatforms(channel.group_selling_pricing_rules || [])

  // Populate ruleAccountNameCache for existing rule accounts
  await populateRuleAccountNameCache()

  showDialog.value = true
}

function openMigratePlatformDialog(platform: GroupPlatform) {
  if (!editingChannel.value) return
  migratingPlatform.value = platform
  const firstAvailable = otherChannelsForMigration.value.find(
    ch => !channelHasPlatformConflict(ch, platform)
  )
  migrateTargetChannelId.value = firstAvailable ? String(firstAvailable.id) : ''
  showMigrateDialog.value = true
}

function closeMigratePlatformDialog() {
  if (migrating.value) return
  showMigrateDialog.value = false
  migratingPlatform.value = null
  migrateTargetChannelId.value = ''
}

function upsertChannelInList(list: Channel[], updated: Channel) {
  const idx = list.findIndex(c => c.id === updated.id)
  if (idx !== -1) {
    list.splice(idx, 1, updated)
  }
}

async function confirmMigratePlatform() {
  if (!canConfirmMigratePlatform.value || !editingChannel.value || !migratingPlatform.value || !selectedMigrateTargetChannel.value) {
    return
  }
  const sourceId = editingChannel.value.id
  const platform = migratingPlatform.value
  const targetChannel = selectedMigrateTargetChannel.value
  const platformLabel = t('admin.groups.platforms.' + platform, catalogPlatformLabel(platform))

  migrating.value = true
  try {
    const res = await adminAPI.channels.migratePlatform(sourceId, {
      platform,
      target_channel_id: targetChannel.id
    })

    if (res.source_channel) {
      upsertChannelInList(channels.value, res.source_channel)
      upsertChannelInList(allChannelsForConflict.value, res.source_channel)
      editingChannel.value = res.source_channel
      persistedPlatforms.value = new Set(apiToForm(res.source_channel).map(s => s.platform))
    }
    if (res.target_channel) {
      upsertChannelInList(channels.value, res.target_channel)
      upsertChannelInList(allChannelsForConflict.value, res.target_channel)
    }

    // Remove the migrated platform section from the open edit form without discarding edits on other tabs.
    const sectionIdx = form.platforms.findIndex(s => s.platform === platform)
    if (sectionIdx !== -1) {
      form.platforms.splice(sectionIdx, 1)
    }
    if (res.moved_group_ids && res.moved_group_ids.length > 0) {
      const movedSet = new Set(res.moved_group_ids)
      for (const section of form.platforms) {
        section.group_ids = section.group_ids.filter(gid => !movedSet.has(gid))
      }
    }
    if (activeTab.value === platform) {
      activeTab.value = 'basic'
    }
    ruleAccountSearchRunner.clearAll()
    clearAllRuleAccountSearchState()

    showMigrateDialog.value = false
    migratingPlatform.value = null
    migrateTargetChannelId.value = ''

    const targetName = res.target_channel?.name || targetChannel.name
    if (res.retained_composite_group_ids && res.retained_composite_group_ids.length > 0) {
      appStore.showSuccess(
        t('admin.channels.form.migratePlatformSuccessRetainedComposite', {
          platform: platformLabel,
          target: targetName
        })
      )
    } else {
      appStore.showSuccess(
        t('admin.channels.form.migratePlatformSuccess', {
          platform: platformLabel,
          target: targetName
        })
      )
    }

    migrating.value = false
    await Promise.all([loadChannels(), loadAllChannelsForConflict()])
  } catch (error: unknown) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.channels.form.migratePlatformError'))
    )
  } finally {
    migrating.value = false
  }
}

/** Distribute flat channel-level rules into the matching platform section based on group_ids */
function distributeRulesToPlatforms(apiRules: AccountStatsPricingRule[]) {
  // Build groupID → platform lookup
  const groupPlatformMap = new Map<number, GroupPlatform>()
  for (const g of allGroups.value) {
    groupPlatformMap.set(g.id, g.platform)
  }

  for (const apiRule of apiRules) {
    // Infer platform from group_ids
    const platforms = new Set<GroupPlatform>()
    for (const gid of apiRule.group_ids || []) {
      const p = groupPlatformMap.get(gid)
      if (p && p !== 'composite') platforms.add(p)
    }
    // If pricing has a platform field, use that as fallback
    if (platforms.size === 0 && apiRule.pricing?.length > 0) {
      const p = apiRule.pricing[0].platform as GroupPlatform | undefined
      if (p) platforms.add(p)
    }
    const targetPlatform = platforms.size >= 1 ? [...platforms][0] : null
    if (!targetPlatform) continue

    const section = form.platforms.find(s => s.platform === targetPlatform)
    if (!section) continue

    const formRule: FormPricingRule = {
      name: apiRule.name || '',
      group_ids: [...(apiRule.group_ids || [])],
      account_ids: [...(apiRule.account_ids || [])],
      pricing: (apiRule.pricing || []).map(p => ({
        models: [...(p.models || [])],
        billing_mode: p.billing_mode,
        input_price: perTokenToMTok(p.input_price),
        output_price: perTokenToMTok(p.output_price),
        cache_write_price: perTokenToMTok(p.cache_write_price),
        cache_write_1h_price: perTokenToMTok(p.cache_write_1h_price),
        cache_write_12h_price: perTokenToMTok(p.cache_write_12h_price),
        cache_read_price: perTokenToMTok(p.cache_read_price),
        reasoning_effort_multipliers: p.reasoning_effort_multipliers ? { ...p.reasoning_effort_multipliers } : null,
        image_input_price: perTokenToMTok(p.image_input_price),
        image_output_price: perTokenToMTok(p.image_output_price),
        image_cache_read_price: perTokenToMTok(p.image_cache_read_price ?? null),
        audio_input_price: perTokenToMTok(p.audio_input_price ?? null),
        audio_output_price: perTokenToMTok(p.audio_output_price ?? null),
        per_request_price: p.per_request_price,
        intervals: apiIntervalsToForm(p.intervals || []),
        time_pricing: createDefaultTimePricingForm()
      } as PricingFormEntry))
    }
    section.account_stats_pricing_rules.push(formRule)
  }
}

/** Populate ruleAccountNameCache by fetching account details for all account_ids in rules */
async function populateRuleAccountNameCache() {
  const allAccountIds = new Set<number>()
  for (const section of form.platforms) {
    for (const rule of section.account_stats_pricing_rules) {
      for (const id of rule.account_ids) {
        allAccountIds.add(id)
      }
    }
  }
  if (allAccountIds.size === 0) return

  // Fetch account details in parallel (batch of individual getById calls)
  const ids = [...allAccountIds]
  const results = await Promise.allSettled(
    ids.map(id => adminAPI.accounts.getById(id))
  )
  for (let i = 0; i < ids.length; i++) {
    const result = results[i]
    if (result.status === 'fulfilled') {
      ruleAccountNameCache.value[ids[i]] = result.value.name
    }
    // If rejected, the cache won't have the name, so it'll show "#ID" which is acceptable
  }
}

function closeDialog() {
  showDialog.value = false
  showMigrateDialog.value = false
  migratingPlatform.value = null
  migrateTargetChannelId.value = ''
  editingChannel.value = null
  persistedPlatforms.value = new Set()
  resetForm()
}

async function handleSubmit() {
  if (submitting.value) return
  if (!form.name.trim()) {
    appStore.showError(t('admin.channels.nameRequired', 'Please enter a channel name'))
    return
  }

  // Check for pricing entries with empty models (would be silently skipped)
  for (const section of form.platforms.filter(s => s.enabled)) {
    if (section.group_ids.length === 0) {
      const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
      appStore.showError(t('admin.channels.noGroupsSelected', { platform: platformLabel }))
      activeTab.value = section.platform
      return
    }
    for (const entry of section.model_pricing) {
      if (entry.models.length === 0) {
        const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
        appStore.showError(t('admin.channels.emptyModelsInPricing', { platform: platformLabel }))
        activeTab.value = section.platform
        return
      }
    }
  }

  // 分组售价规则：倍率模式必须填写正倍率；逐模型模式必须补全模型单价。
  for (const section of form.platforms.filter(s => s.enabled)) {
    const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
    for (const rule of section.group_selling_pricing_rules) {
      if (rule.group_ids.length === 0) {
        appStore.showError(t('admin.channels.form.groupSellingRuleGroupsRequired', { platform: platformLabel }))
        activeTab.value = section.platform
        return
      }
      if (rule.pricing_mode === 'multiplier') {
        if (!isPositiveNumber(rule.rate_multiplier)) {
          appStore.showError(t('admin.channels.form.groupSellingRuleMultiplierPositive'))
          activeTab.value = section.platform
          return
        }
        continue
      }
      if (rule.pricing.length === 0) {
        appStore.showError(t('admin.channels.form.groupSellingRulePricingRequired', { platform: platformLabel }))
        activeTab.value = section.platform
        return
      }
      for (const entry of rule.pricing) {
        if (entry.models.length === 0) {
          appStore.showError(t('admin.channels.form.groupSellingRuleModelsRequired', { platform: platformLabel }))
          activeTab.value = section.platform
          return
        }
        if (!isValidPositiveMultiplier(entry.rate_multiplier)) {
          const modelLabel = entry.models.join(', ')
          appStore.showError(`${platformLabel} - ${modelLabel}: ${t('admin.channels.form.modelRateMultiplierPositive')}`)
          activeTab.value = section.platform
          return
        }
        if (!hasGroupSellingEntryPrice(entry)) {
          const modelLabel = entry.models.join(', ')
          appStore.showError(t('admin.channels.form.groupSellingRulePriceRequired', {
            platform: platformLabel,
            model: modelLabel,
          }))
          activeTab.value = section.platform
          return
        }
      }
    }
  }

  // Check model pattern conflicts per platform (duplicate / wildcard overlap)
  for (const section of form.platforms.filter(s => s.enabled)) {
    // Collect all pricing models for this platform
    const allModels: string[] = []
    for (const entry of section.model_pricing) {
      allModels.push(...entry.models)
    }
    const pricingConflict = findModelConflict(allModels)
    if (pricingConflict) {
      appStore.showError(
        t('admin.channels.modelConflict',
          { model1: pricingConflict[0], model2: pricingConflict[1] })
      )
      activeTab.value = section.platform
      return
    }
    // Check model mapping source pattern conflicts
    const mappingKeys = Object.keys(section.model_mapping)
    if (mappingKeys.length > 0) {
      const mappingConflict = findModelConflict(mappingKeys)
      if (mappingConflict) {
        appStore.showError(
          t('admin.channels.mappingConflict',
            { model1: mappingConflict[0], model2: mappingConflict[1] })
        )
        activeTab.value = section.platform
        return
      }
    }
  }

  // 校验 per_request/image 模式必须有价格 (只校验启用的平台)
  // 分组售价规则卡只填倍率时以渠道原「模型定价」为基准，无需重复填写价格。
  for (const section of form.platforms.filter(s => s.enabled)) {
    const entries = [
      ...section.model_pricing,
      ...section.group_selling_pricing_rules
        .flatMap(rule => rule.pricing)
        .filter(entry => !isPositiveNumber(entry.rate_multiplier)),
    ]
    for (const entry of entries) {
      if (entry.models.length === 0) continue
      if ((entry.billing_mode === 'per_request' || entry.billing_mode === 'image') &&
          (entry.per_request_price == null || entry.per_request_price === '') &&
          (!entry.intervals || entry.intervals.length === 0)) {
        appStore.showError(t('admin.channels.form.perRequestPriceRequired'))
        return
      }
    }
  }

  // 思考等级倍率同时适用于渠道计价和独立的账号统计计价规则。
  for (const section of form.platforms.filter(s => s.enabled)) {
    const entries = [
      ...section.model_pricing,
      ...section.account_stats_pricing_rules.flatMap(rule => rule.pricing),
      ...section.group_selling_pricing_rules.flatMap(rule => rule.pricing),
    ]
    for (const entry of entries) {
      const error = validateReasoningEffortMultipliers(entry.reasoning_effort_multipliers, t)
      if (!error) continue
      const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
      const modelLabel = entry.models.join(', ') || t('admin.channels.form.unnamed')
      appStore.showError(`${platformLabel} - ${modelLabel}: ${error}`)
      activeTab.value = section.platform
      return
    }
  }

  // 校验区间合法性（范围、重叠等）
  for (const section of form.platforms.filter(s => s.enabled)) {
    for (const entry of section.group_selling_pricing_rules.flatMap(rule => rule.pricing)) {
      if (isValidPositiveMultiplier(entry.rate_multiplier)) continue
      const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
      const modelLabel = entry.models.join(', ') || t('admin.channels.form.unnamed')
      appStore.showError(`${platformLabel} - ${modelLabel}: ${t('admin.channels.form.modelRateMultiplierPositive')}`)
      activeTab.value = section.platform
      return
    }
    const entries = [
      ...section.model_pricing,
      ...section.group_selling_pricing_rules.flatMap(rule => rule.pricing),
    ]
    for (const entry of entries) {
      if (!isValidPositiveMultiplier(entry.fast_multiplier) ||
          !isValidPositiveMultiplier(entry.flex_multiplier) ||
          !isValidPositiveMultiplier(entry.ultrafast_multiplier)) {
        const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
        const modelLabel = entry.models.join(', ') || t('admin.channels.form.unnamed')
        appStore.showError(`${platformLabel} - ${modelLabel}: ${t('admin.channels.form.multiplierPositive')}`)
        activeTab.value = section.platform
        return
      }
      if (!entry.intervals || entry.intervals.length === 0) continue
      const intervalErr = validateIntervals(entry.intervals, entry.billing_mode, t)
      if (intervalErr) {
        const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
        const modelLabel = entry.models.join(', ') || t('admin.channels.form.unnamed')
        appStore.showError(`${platformLabel} - ${modelLabel}: ${intervalErr}`)
        activeTab.value = section.platform
        return
      }
    }
  }

  // 校验时间段定价，并切换到对应平台便于修正
  for (const section of form.platforms.filter(s => s.enabled)) {
    const entries = [
      ...section.model_pricing,
      ...section.group_selling_pricing_rules.flatMap(rule => rule.pricing),
    ]
    for (const entry of entries) {
      const timePricingError = validateTimePricing(entry.time_pricing, t)
      if (timePricingError) {
        const platformLabel = t('admin.groups.platforms.' + section.platform, catalogPlatformLabel(section.platform))
        const modelLabel = entry.models.join(', ') || t('admin.channels.form.unnamed')
        appStore.showError(`${platformLabel} - ${modelLabel}: ${timePricingError}`)
        activeTab.value = section.platform
        return
      }
    }
  }

  const { group_ids, model_pricing, model_mapping, features_config } = formToAPI()

  submitting.value = true
  try {
    if (editingChannel.value) {
      const req: UpdateChannelRequest = {
        name: form.name.trim(),
        description: form.description.trim(),
        status: form.status,
        group_ids,
        model_pricing,
        model_mapping: Object.keys(model_mapping).length > 0 ? model_mapping : {},
        billing_model_source: form.billing_model_source,
        restrict_models: form.restrict_models,
        features_config,
        apply_pricing_to_account_stats: form.apply_pricing_to_account_stats,
        account_stats_pricing_rules: accountStatsRulesToAPI(),
        group_selling_pricing_rules: groupSellingRulesToAPI()
      }
      const updated = await adminAPI.channels.update(editingChannel.value.id, req)
      if (updated && typeof updated.id === 'number') {
        const idx = channels.value.findIndex(c => c.id === updated.id)
        if (idx !== -1) {
          channels.value.splice(idx, 1, updated)
        }
      }
      appStore.showSuccess(t('admin.channels.updateSuccess', 'Channel updated'))
    } else {
      const req: CreateChannelRequest = {
        name: form.name.trim(),
        description: form.description.trim() || undefined,
        group_ids,
        model_pricing,
        model_mapping: Object.keys(model_mapping).length > 0 ? model_mapping : {},
        billing_model_source: form.billing_model_source,
        restrict_models: form.restrict_models,
        features_config,
        apply_pricing_to_account_stats: form.apply_pricing_to_account_stats,
        account_stats_pricing_rules: accountStatsRulesToAPI(),
        group_selling_pricing_rules: groupSellingRulesToAPI()
      }
      await adminAPI.channels.create(req)
      appStore.showSuccess(t('admin.channels.createSuccess', 'Channel created'))
    }
    closeDialog()
    submitting.value = false
    await loadChannels()
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, editingChannel.value
      ? t('admin.channels.updateError', 'Failed to update channel')
      : t('admin.channels.createError', 'Failed to create channel')))
  } finally {
    submitting.value = false
  }
}

// ── Toggle status ──
async function toggleChannelStatus(channel: Channel) {
  const newStatus = channel.status === 'active' ? 'disabled' : 'active'
  try {
    await adminAPI.channels.update(channel.id, { status: newStatus })
    if (filters.status && filters.status !== newStatus) {
      // Item no longer matches the active filter — reload list
      await loadChannels()
    } else {
      channel.status = newStatus
    }
  } catch (error) {
    appStore.showError(t('admin.channels.updateError', 'Failed to update channel'))
    console.error('Error toggling channel status:', error)
  }
}

// ── Delete ──
function handleDelete(channel: Channel) {
  deletingChannel.value = channel
  showDeleteDialog.value = true
}

async function confirmDelete() {
  if (!deletingChannel.value) return

  try {
    await adminAPI.channels.remove(deletingChannel.value.id)
    appStore.showSuccess(t('admin.channels.deleteSuccess', 'Channel deleted'))
    showDeleteDialog.value = false
    deletingChannel.value = null
    loadChannels()
  } catch (error: unknown) {
    appStore.showError(extractApiErrorMessage(error, t('admin.channels.deleteError', 'Failed to delete channel')))
  }
}

// ── Lifecycle ──
onMounted(() => {
  loadChannels()
  loadGroups()
  loadWebSearchGlobalState()
  document.addEventListener('click', handleRuleAccountClickOutside)
})

onUnmounted(() => {
  clearTimeout(searchTimeout)
  abortController?.abort()
  document.removeEventListener('click', handleRuleAccountClickOutside)
  ruleAccountSearchRunner.clearAll()
  clearAllRuleAccountSearchState()
})
</script>

<style scoped>
.channel-dialog-body {
  display: flex;
  flex-direction: column;
  flex: 1 1 0%;
  min-height: 0;
}

.channel-tab {
  @apply flex items-center gap-1.5 px-3 py-2.5 text-sm font-medium border-b-2 transition-colors whitespace-nowrap;
}

.channel-tab-active {
  @apply border-primary-600 text-primary-600 dark:border-primary-400 dark:text-primary-400;
}

.channel-tab-inactive {
  @apply border-transparent text-gray-500 hover:text-gray-700 hover:border-gray-300 dark:text-gray-400 dark:hover:text-gray-300;
}
</style>
