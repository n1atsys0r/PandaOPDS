<template>
  <div class="space-y-6">
    <!-- Active Circuit Alert Banner (if circuit is open) -->
    <div
      v-if="isCircuitActive"
      class="rounded-xl border border-signal-error/30 bg-signal-error/10 p-4 text-foreground"
    >
      <div
        class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4"
      >
        <div class="flex items-start gap-3">
          <div
            class="p-2 rounded-lg bg-signal-error/15 text-signal-error shrink-0"
          >
            <Flame class="size-4" />
          </div>
          <div>
            <div class="flex items-center gap-2">
              <h3 class="text-sm font-medium text-signal-error">
                {{ t("dashboard.circuit_active_banner") }}
              </h3>
              <Badge
                variant="destructive"
                class="text-xs font-mono px-2 py-0 h-5"
              >
                {{ activeReasonLabel }}
              </Badge>
            </div>
            <p class="text-xs text-muted-foreground mt-1">
              {{ t("dashboard.circuit_active_desc") }}
              <span
                v-if="cooldownLeft > 0"
                class="font-mono tabular-nums font-medium text-foreground ml-1"
              >
                ({{ t("dashboard.cooldown_remaining") }}:
                {{ Math.ceil(cooldownLeft) }}s)
              </span>
            </p>
          </div>
        </div>
        <div class="flex items-center gap-2 self-end sm:self-center">
          <Button
            v-if="activeIncidentId"
            variant="outline"
            size="xs"
            class="h-8 gap-1.5 border-signal-error/30 hover:bg-signal-error/10 hover:text-signal-error"
            @click="openIncident(activeIncidentId)"
          >
            <Eye class="size-4" />
            {{ t("dashboard.view_postmortem") }}
          </Button>
          <Button
            variant="destructive"
            size="xs"
            class="h-8 gap-1.5"
            :disabled="s.resettingCircuit.value"
            @click="confirmReset"
          >
            <RotateCcw
              class="size-4"
              :class="{ 'animate-spin': s.resettingCircuit.value }"
            />
            {{ t("dashboard.reset_circuit_btn") }}
          </Button>
        </div>
      </div>
    </div>

    <!-- Time Range Selector & Top Bar -->
    <div class="space-y-4">
      <div
        class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3"
      >
        <div
          class="inline-flex items-center gap-1 p-1 rounded-lg bg-muted/60 border border-border text-xs font-mono"
        >
          <button
            type="button"
            class="px-3 py-1 rounded-md transition-colors duration-150 ease-[cubic-bezier(0.22,1,0.36,1)] text-xs font-medium cursor-pointer"
            :class="
              currentRange === '24h'
                ? 'bg-background text-foreground border border-border'
                : 'text-muted-foreground hover:text-foreground border border-transparent'
            "
            @click="selectRange('24h')"
          >
            {{ t("dashboard.range_24h") }}
          </button>
          <button
            type="button"
            class="px-3 py-1 rounded-md transition-colors duration-150 ease-[cubic-bezier(0.22,1,0.36,1)] text-xs font-medium cursor-pointer"
            :class="
              currentRange === '7d'
                ? 'bg-background text-foreground border border-border'
                : 'text-muted-foreground hover:text-foreground border border-transparent'
            "
            @click="selectRange('7d')"
          >
            {{ t("dashboard.range_7d") }}
          </button>
        </div>

        <div
          class="flex items-center gap-3 text-xs text-muted-foreground font-mono tabular-nums"
        >
          <span class="hidden sm:inline">
            {{ t("dashboard.updated_at") }}: {{ lastUpdateTime }}
          </span>
          <Button
            variant="ghost"
            size="xs"
            class="h-8 text-xs gap-1.5 text-muted-foreground hover:text-foreground"
            @click="refreshData"
          >
            <RotateCcw class="size-3.5" />
            <span>{{ t("common.refresh") }}</span>
          </Button>
        </div>
      </div>

      <!-- Unified Telemetry Strip -->
      <div
        class="grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-border rounded-xl border border-border bg-card"
      >
        <div class="p-4 sm:p-5 space-y-1">
          <div class="text-xs font-medium text-muted-foreground">
            {{
              t("dashboard.period_requests") || t("dashboard.outbound_requests")
            }}
          </div>
          <div
            class="text-2xl font-medium font-mono tabular-nums text-foreground"
          >
            {{ summary.total_requests }}
          </div>
        </div>

        <div class="p-4 sm:p-5 space-y-1">
          <div class="text-xs font-medium text-muted-foreground">
            {{ t("dashboard.success_rate") }}
          </div>
          <div
            class="text-2xl font-medium font-mono tabular-nums"
            :class="
              summary.success_rate < 90
                ? 'text-signal-error'
                : 'text-foreground'
            "
          >
            {{ summary.success_rate }}%
          </div>
        </div>

        <div class="p-4 sm:p-5 space-y-1">
          <div class="text-xs font-medium text-muted-foreground">
            {{ t("dashboard.failures_count") }}
          </div>
          <div
            class="text-2xl font-medium font-mono tabular-nums"
            :class="
              summary.failures > 0 ? 'text-signal-error' : 'text-foreground'
            "
          >
            {{ summary.failures }}
          </div>
        </div>

        <div class="p-4 sm:p-5 space-y-1">
          <div class="text-xs font-medium text-muted-foreground">
            {{ t("dashboard.avg_duration") }}
          </div>
          <div
            class="text-2xl font-medium font-mono tabular-nums text-foreground"
          >
            {{ summary.avg_duration_ms }}
            <span class="text-xs font-normal text-muted-foreground">ms</span>
          </div>
        </div>
      </div>

      <!-- Asymmetric 2:1 Telemetry Moment: Main Chart + Ranked Breakdowns -->
      <div class="grid grid-cols-1 lg:grid-cols-3 gap-4 items-stretch">
        <!-- Main Visual: Request Activity Bar Chart -->
        <Card class="lg:col-span-2 border-border flex flex-col">
          <CardHeader class="pb-3 border-b border-border/60">
            <div
              class="flex flex-col sm:flex-row sm:items-center justify-between gap-2"
            >
              <div>
                <CardTitle class="text-sm font-medium text-foreground">
                  {{ t("dashboard.request_activity") }}
                </CardTitle>
                <CardDescription class="text-xs text-muted-foreground mt-1">
                  {{ t("dashboard.request_activity_desc") }}
                </CardDescription>
              </div>

              <!-- Legend -->
              <div
                class="flex items-center gap-4 text-xs text-muted-foreground font-mono"
              >
                <span class="flex items-center gap-1.5">
                  <span class="size-2 rounded-full bg-signal-ok"></span>
                  {{ t("dashboard.success_req") }}
                </span>
                <span class="flex items-center gap-1.5">
                  <span class="size-2 rounded-full bg-signal-warn"></span>
                  {{ t("dashboard.error_req") }}
                </span>
                <span class="flex items-center gap-1.5">
                  <span class="size-2 rounded-full bg-signal-error"></span>
                  {{ t("dashboard.circuit_req") }}
                </span>
              </div>
            </div>
          </CardHeader>

          <CardContent class="pt-6 pb-4 space-y-3 flex-1 flex flex-col justify-end">
            <!-- The Bar Chart Container -->
            <div class="relative h-56 sm:h-64 w-full flex flex-col justify-end">
              <!-- Background Y-Axis Guide Lines -->
              <div
                class="absolute inset-x-0 inset-y-0 flex flex-col justify-between pointer-events-none"
              >
                <div
                  class="border-b border-border/50 w-full flex items-center justify-end pr-1 text-xs font-mono tabular-nums text-muted-foreground/70"
                >
                  {{ maxBarVolume }}
                </div>
                <div
                  class="border-b border-border/30 w-full flex items-center justify-end pr-1 text-xs font-mono tabular-nums text-muted-foreground/60"
                >
                  {{ Math.round(maxBarVolume / 2) }}
                </div>
                <div
                  class="border-b border-border/50 w-full flex items-center justify-end pr-1 text-xs font-mono tabular-nums text-muted-foreground/70"
                >
                  0
                </div>
              </div>

              <!-- Bars Flow -->
              <TooltipProvider :delay-duration="50">
                <div
                  class="relative z-10 w-full h-full flex items-end px-1"
                  :class="
                    currentRange === '7d'
                      ? 'gap-0.5 sm:gap-1'
                      : 'gap-1 sm:gap-1.5'
                  "
                >
                  <Tooltip
                    v-for="(slot, idx) in activitySlots"
                    :key="slot.timestamp || idx"
                  >
                    <TooltipTrigger as-child>
                      <div
                        class="flex-1 h-full flex flex-col justify-end items-center group cursor-pointer"
                      >
                        <!-- Bar Column -->
                        <div
                          class="w-full rounded-t-[2px] flex flex-col justify-end overflow-hidden"
                          :style="{
                            height: barHeightPercent(slot),
                          }"
                        >
                          <!-- Circuit Open or Blocked slice (top) -->
                          <div
                            v-if="
                              slot.status === 'circuit_open' ||
                              slot.blocked_count > 0
                            "
                            class="w-full bg-signal-error"
                            :style="{ height: blockedHeightPercent(slot) }"
                          ></div>
                          <!-- Error / Failure slice (middle) -->
                          <div
                            v-if="
                              slot.failure_count > 0 &&
                              slot.status !== 'circuit_open'
                            "
                            class="w-full bg-signal-warn"
                            :style="{ height: errorHeightPercent(slot) }"
                          ></div>
                          <!-- Success slice (bottom) -->
                          <div
                            v-if="
                              slot.success_count > 0 &&
                              slot.status !== 'circuit_open'
                            "
                            class="w-full bg-signal-ok/85 group-hover:bg-signal-ok transition-colors duration-150 ease-[cubic-bezier(0.22,1,0.36,1)] flex-1"
                          ></div>
                        </div>

                        <!-- Idle / Zero Stub -->
                        <div
                          v-if="
                            slot.total_count === 0 &&
                            slot.status !== 'circuit_open'
                          "
                          class="w-full h-0.5 bg-border group-hover:bg-muted-foreground/40 transition-colors duration-150"
                        ></div>
                      </div>
                    </TooltipTrigger>
                    <TooltipContent
                      side="top"
                      :side-offset="6"
                      class="flex flex-col items-start gap-1.5 text-xs py-2 px-3 font-mono tabular-nums"
                    >
                      <div class="font-medium text-background">
                        {{ slot.label }}
                      </div>
                      <div class="flex items-center gap-3 text-background/90">
                        <span class="inline-flex items-center gap-1.5">
                          <span class="size-2 rounded-full bg-signal-ok"></span>
                          {{ slot.success_count }}
                        </span>
                        <span
                          v-if="slot.failure_count > 0"
                          class="inline-flex items-center gap-1.5"
                        >
                          <span class="size-2 rounded-full bg-signal-warn"></span>
                          {{ slot.failure_count }}
                        </span>
                        <span
                          v-if="slot.blocked_count > 0"
                          class="inline-flex items-center gap-1.5"
                        >
                          <span class="size-2 rounded-full bg-signal-error"></span>
                          {{ slot.blocked_count }}
                        </span>
                        <span class="text-background/60">
                          · {{ t("dashboard.reqs_unit", { count: slot.total_count }) }}
                        </span>
                      </div>
                      <div
                        v-if="slot.status === 'circuit_open'"
                        class="inline-flex items-center gap-1.5 text-signal-error font-medium"
                      >
                        <span class="size-2 rounded-full bg-signal-error"></span>
                        {{ reasonLabel(slot.reason) }}
                      </div>
                    </TooltipContent>
                  </Tooltip>
                </div>
              </TooltipProvider>
            </div>

            <!-- X-Axis Timeline Labels -->
            <div
              class="flex items-center justify-between text-xs font-mono tabular-nums text-muted-foreground pt-2 px-1 border-t border-border/50"
            >
              <span>{{ firstSlotLabel }}</span>
              <span class="hidden md:inline">{{ quarterSlotLabel }}</span>
              <span class="hidden sm:inline">{{ midSlotLabel }}</span>
              <span class="hidden md:inline">{{ threeQuarterSlotLabel }}</span>
              <span>{{ lastSlotLabel }}</span>
            </div>
          </CardContent>
        </Card>

        <!-- Narrower Ranked Breakdowns Column -->
        <Card class="border-border flex flex-col">
          <CardHeader class="pb-3 border-b border-border/60">
            <CardTitle class="text-sm font-medium text-foreground">
              {{ t("dashboard.request_sources") }}
            </CardTitle>
            <CardDescription class="text-xs text-muted-foreground mt-1">
              {{ t("dashboard.request_sources_desc") }}
            </CardDescription>
          </CardHeader>
          <CardContent class="pt-4 space-y-5 flex-1">
            <div class="space-y-3">
              <div
                v-for="source in requestSources"
                :key="source.key"
                class="space-y-1.5 text-xs font-mono tabular-nums"
              >
                <div
                  class="flex items-center justify-between text-muted-foreground"
                >
                  <span class="text-foreground font-medium">{{
                    source.label
                  }}</span>
                  <span>{{ source.count }}</span>
                </div>
                <div class="w-full bg-muted rounded-xs h-1 overflow-hidden">
                  <div
                    class="h-full rounded-xs"
                    :class="source.count > 0 ? 'bg-foreground/70' : 'bg-muted'"
                    :style="{ width: `${source.percentage}%` }"
                  ></div>
                </div>
              </div>
            </div>

            <div class="pt-4 border-t border-border/60 space-y-3">
              <div>
                <div class="text-sm font-medium text-foreground">
                  {{ t("dashboard.failure_causes") }}
                </div>
                <div class="text-xs text-muted-foreground mt-0.5">
                  {{ t("dashboard.failure_causes_desc") }}
                </div>
              </div>
              <div class="space-y-3">
                <div
                  v-for="cause in failureCauses"
                  :key="cause.key"
                  class="space-y-1.5 text-xs font-mono tabular-nums"
                >
                  <div
                    class="flex items-center justify-between text-muted-foreground"
                  >
                    <span class="text-foreground font-medium">{{
                      cause.label
                    }}</span>
                    <span>{{ cause.count }}</span>
                  </div>
                  <div class="w-full bg-muted rounded-xs h-1 overflow-hidden">
                    <div
                      class="h-full rounded-xs"
                      :class="
                        cause.count > 0 ? causeColorClass(cause.key) : 'bg-muted'
                      "
                      :style="{ width: `${cause.percentage}%` }"
                    ></div>
                  </div>
                </div>
              </div>
            </div>
          </CardContent>
        </Card>
      </div>
    </div>

    <!-- Recent Incidents & Flight Recorder Card -->
    <Card class="border-border">
      <CardHeader class="pb-3 border-b border-border/60">
        <div class="flex items-center justify-between">
          <CardTitle class="text-sm font-medium text-foreground">
            {{ t("dashboard.incidents_title") }}
          </CardTitle>
          <span
            v-if="incidentsList.length > 0"
            class="text-xs font-mono tabular-nums text-muted-foreground"
          >
            {{ t("dashboard.items_count", { count: incidentsList.length }) }}
          </span>
        </div>
      </CardHeader>

      <CardContent class="pt-4">
        <!-- Empty state -->
        <div
          v-if="incidentsList.length === 0"
          class="flex items-center gap-3 p-4 rounded-lg border border-border/60 bg-muted/20 text-xs text-muted-foreground"
        >
          <ShieldCheck class="size-4 text-muted-foreground shrink-0" />
          <span>{{ t("dashboard.incidents_empty") }}</span>
        </div>

        <!-- Incidents List -->
        <div
          v-else
          class="divide-y divide-border/60 rounded-lg border border-border overflow-hidden"
        >
          <div
            v-for="inc in incidentsList"
            :key="inc.id"
            class="flex flex-col sm:flex-row sm:items-center justify-between p-4 gap-3 bg-card hover:bg-muted/30 transition-colors duration-150 ease-[cubic-bezier(0.22,1,0.36,1)]"
          >
            <div class="flex items-start sm:items-center gap-3 min-w-0">
              <span
                class="size-2 rounded-full mt-1.5 sm:mt-0 shrink-0"
                :class="
                  inc.state === 'ongoing'
                    ? 'bg-signal-error'
                    : inc.state === 'recovered'
                      ? 'bg-foreground'
                      : 'bg-muted-foreground'
                "
              ></span>
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <Badge
                    :variant="
                      inc.state === 'ongoing' ? 'destructive' : 'secondary'
                    "
                    class="text-xs px-2 py-0 h-5 font-mono font-normal"
                  >
                    {{ stateLabel(inc.state) }}
                  </Badge>
                  <Badge
                    variant="outline"
                    class="text-xs px-2 py-0 h-5 font-mono font-normal text-muted-foreground"
                  >
                    {{ reasonLabel(inc.reason) }}
                  </Badge>
                  <span
                    class="text-xs font-mono tabular-nums text-muted-foreground"
                  >
                    {{ formatFriendlyTime(inc.started_at) }}
                  </span>
                  <span
                    v-if="inc.duration_sec > 0"
                    class="text-xs font-mono tabular-nums text-muted-foreground"
                  >
                    · {{ Math.round(inc.duration_sec) }}s
                  </span>
                </div>
                <div
                  class="text-xs font-mono text-foreground/80 mt-1 truncate max-w-80 sm:max-w-lg"
                >
                  {{ inc.trigger_summary || inc.trigger_path || "—" }}
                </div>
              </div>
            </div>

            <div
              class="flex items-center gap-3 self-end sm:self-center shrink-0"
            >
              <span
                v-if="inc.blocked_count > 0"
                class="text-xs font-mono tabular-nums text-muted-foreground"
              >
                {{
                  t("dashboard.shielded_requests_count", {
                    count: inc.blocked_count,
                  })
                }}
              </span>
              <Button
                variant="ghost"
                size="xs"
                class="h-7 text-xs gap-1 text-muted-foreground hover:text-foreground"
                @click="openIncident(inc.id)"
              >
                <span>{{ t("dashboard.view_postmortem") }}</span>
                <ArrowUpRight class="size-3.5" />
              </Button>
            </div>
          </div>
        </div>
      </CardContent>
    </Card>

    <!-- Post-Mortem Flight Recorder Sheet -->
    <Sheet v-model:open="s.incidentSheetOpen.value">
      <SheetContent
        side="right"
        class="w-full sm:max-w-xl md:max-w-2xl overflow-y-auto"
      >
        <SheetHeader class="pb-3 border-b border-border/60">
          <div class="flex items-center gap-2">
            <Radio class="size-4 text-signal-error" />
            <SheetTitle class="text-base font-medium">
              {{ t("dashboard.postmortem_title") }}
            </SheetTitle>
          </div>
          <SheetDescription class="text-xs text-muted-foreground">
            {{ t("dashboard.postmortem_desc") }}
          </SheetDescription>
        </SheetHeader>

        <div v-if="currentIncident" class="py-4 space-y-6">
          <!-- Overview Status Row -->
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div class="p-3 rounded-lg border border-border bg-muted/30">
              <div class="text-xs font-medium text-muted-foreground">
                {{ t("dashboard.duration") }}
              </div>
              <div
                class="text-sm font-medium font-mono tabular-nums text-foreground mt-1"
              >
                {{
                  currentIncident.duration_sec > 0
                    ? `${Math.round(currentIncident.duration_sec)}s`
                    : currentIncident.state === "ongoing"
                      ? t("dashboard.state_ongoing")
                      : "—"
                }}
              </div>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/30">
              <div class="text-xs font-medium text-muted-foreground">
                {{ t("dashboard.blocked_shielded") }}
              </div>
              <div
                class="text-sm font-medium font-mono tabular-nums text-foreground mt-1"
              >
                {{
                  t("dashboard.reqs_unit", {
                    count: currentIncident.blocked_count,
                  })
                }}
              </div>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/30">
              <div class="text-xs font-medium text-muted-foreground">
                {{ t("dashboard.status_label") }}
              </div>
              <div class="text-sm font-medium font-mono text-foreground mt-1">
                {{ stateLabel(currentIncident.state) }}
              </div>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/30">
              <div class="text-xs font-medium text-muted-foreground">
                {{ t("dashboard.reason_label") }}
              </div>
              <div
                class="text-sm font-medium font-mono text-foreground mt-1 truncate"
                :title="currentIncident.reason"
              >
                {{ reasonLabel(currentIncident.reason) }}
              </div>
            </div>
          </div>

          <!-- Ground Zero Trigger Callout -->
          <div
            class="rounded-xl border border-signal-error/30 bg-signal-error/5 p-4 space-y-2"
          >
            <div
              class="flex items-center gap-2 text-signal-error font-medium text-xs"
            >
              <Flame class="size-4" />
              <span>{{ t("dashboard.ground_zero") }}</span>
            </div>
            <div
              class="font-mono text-xs bg-background p-3 rounded-lg border border-border text-foreground break-all"
            >
              <div class="text-muted-foreground font-medium">
                {{ currentIncident.trigger_trace?.method || "GET" }}
                {{
                  currentIncident.trigger_trace?.path ||
                  currentIncident.trigger_summary
                }}
              </div>
              <div
                v-if="currentIncident.trigger_error"
                class="text-signal-error font-medium mt-1"
              >
                {{ currentIncident.trigger_error }}
              </div>
            </div>
          </div>

          <!-- Chrono-Tape Timeline -->
          <div class="space-y-4">
            <!-- 1. Traces Before -->
            <div>
              <div class="flex items-center justify-between mb-2">
                <span
                  class="text-xs font-medium text-foreground flex items-center gap-1.5"
                >
                  <Clock class="size-4 text-muted-foreground" />
                  {{ t("dashboard.traces_before") }}
                </span>
                <span class="text-xs font-mono tabular-nums text-muted-foreground">
                  {{
                    t("dashboard.traces_count", {
                      count: currentIncident.traces_before?.length || 0,
                    })
                  }}
                </span>
              </div>
              <div
                v-if="
                  !currentIncident.traces_before ||
                  currentIncident.traces_before.length === 0
                "
                class="text-xs text-muted-foreground p-3 bg-muted/20 border border-border rounded-lg"
              >
                {{ t("dashboard.no_recent_traces") }}
              </div>
              <div v-else class="space-y-2 max-h-48 overflow-y-auto pr-1">
                <div
                  v-for="tr in currentIncident.traces_before"
                  :key="tr.id"
                  class="flex items-center justify-between p-3 rounded-lg text-xs font-mono bg-muted/20 border border-border/60 hover:bg-muted/40 transition-colors duration-150"
                >
                  <div class="flex items-center gap-2 truncate">
                    <Badge
                      variant="outline"
                      class="text-xs px-1.5 py-0 h-5 font-normal text-muted-foreground shrink-0"
                    >
                      {{ tr.kind || "req" }}
                    </Badge>
                    <span class="text-muted-foreground tabular-nums shrink-0">{{
                      formatTime(tr.timestamp)
                    }}</span>
                    <span class="truncate text-foreground"
                      >{{ tr.method }} {{ tr.path }}</span
                    >
                  </div>
                  <div class="flex items-center gap-2 shrink-0 tabular-nums">
                    <span
                      v-if="tr.client_ip"
                      class="text-muted-foreground text-xs hidden sm:inline"
                      >{{ tr.client_ip }}</span
                    >
                    <span
                      :class="
                        tr.status >= 500
                          ? 'text-signal-error font-medium'
                          : 'text-foreground font-medium'
                      "
                    >
                      {{ tr.status }}
                    </span>
                  </div>
                </div>
              </div>
            </div>

            <!-- 2. Shielded During -->
            <div
              v-if="
                currentIncident.traces_during &&
                currentIncident.traces_during.length > 0
              "
            >
              <div class="flex items-center justify-between mb-2">
                <span
                  class="text-xs font-medium text-signal-error flex items-center gap-1.5"
                >
                  <ShieldCheck class="size-4" />
                  {{ t("dashboard.traces_during") }}
                </span>
                <span class="text-xs font-mono tabular-nums text-muted-foreground">
                  {{
                    t("dashboard.sampled_count", {
                      count: currentIncident.traces_during.length,
                    })
                  }}
                </span>
              </div>
              <div class="space-y-2 max-h-44 overflow-y-auto pr-1">
                <div
                  v-for="tr in currentIncident.traces_during"
                  :key="tr.id"
                  class="flex items-center justify-between p-3 rounded-lg text-xs font-mono bg-signal-error/5 border border-signal-error/20"
                >
                  <div class="flex items-center gap-2 truncate">
                    <Badge
                      variant="destructive"
                      class="text-xs px-1.5 py-0 h-5 font-normal shrink-0"
                    >
                      503
                    </Badge>
                    <span class="text-muted-foreground tabular-nums shrink-0">{{
                      formatTime(tr.timestamp)
                    }}</span>
                    <span class="truncate text-foreground"
                      >{{ tr.method }} {{ tr.path }}</span
                    >
                  </div>
                  <span class="text-signal-error font-medium shrink-0">503</span>
                </div>
              </div>
            </div>

            <!-- 3. Post-Recovery Probes -->
            <div
              v-if="
                currentIncident.traces_after &&
                currentIncident.traces_after.length > 0
              "
            >
              <div class="flex items-center justify-between mb-2">
                <span
                  class="text-xs font-medium text-foreground flex items-center gap-1.5"
                >
                  <Activity class="size-4 text-muted-foreground" />
                  {{ t("dashboard.traces_after") }}
                </span>
                <span class="text-xs font-mono tabular-nums text-muted-foreground">
                  {{
                    t("dashboard.traces_count", {
                      count: currentIncident.traces_after.length,
                    })
                  }}
                </span>
              </div>
              <div class="space-y-2 max-h-36 overflow-y-auto pr-1">
                <div
                  v-for="tr in currentIncident.traces_after"
                  :key="tr.id"
                  class="flex items-center justify-between p-3 rounded-lg text-xs font-mono bg-muted/20 border border-border/60"
                >
                  <div class="flex items-center gap-2 truncate">
                    <Badge
                      variant="secondary"
                      class="text-xs px-1.5 py-0 h-5 font-normal shrink-0"
                    >
                      {{ tr.kind || "probe" }}
                    </Badge>
                    <span class="text-muted-foreground tabular-nums shrink-0">{{
                      formatTime(tr.timestamp)
                    }}</span>
                    <span class="truncate text-foreground"
                      >{{ tr.method }} {{ tr.path }}</span
                    >
                  </div>
                  <span class="text-foreground font-medium tabular-nums shrink-0">{{
                    tr.status
                  }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </SheetContent>
    </Sheet>
  </div>
</template>

<script setup>
import { computed, ref } from "vue";
import { useI18n } from "@/i18n";
import { useApp } from "@/state";
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardAction,
  CardContent,
} from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from "@/components/ui/sheet";
import {
  Activity,
  ShieldCheck,
  Flame,
  RotateCcw,
  Eye,
  ArrowUpRight,
  Clock,
  Radio,
} from "@lucide/vue";

const { t } = useI18n();
const s = useApp();

const currentRange = computed(() => s.incidentRange?.value || "24h");

const lastUpdateTime = ref(
  new Date().toLocaleTimeString([], { hour12: false }),
);

const summary = computed(() => {
  return (
    s.incidents.value?.summary || {
      total_requests: 0,
      success_rate: 100,
      failures: 0,
      avg_duration_ms: 0,
    }
  );
});

const activitySlots = computed(() => {
  return s.incidents.value?.activity || [];
});

const maxBarVolume = computed(() => {
  let m = 0;
  for (const slot of activitySlots.value) {
    if (slot.total_count > m) m = slot.total_count;
  }
  return m > 0 ? m : 10;
});

const failureCauses = computed(() => {
  return s.incidents.value?.failure_causes || [];
});

const requestSources = computed(() => {
  return s.incidents.value?.request_sources || [];
});

const firstSlotLabel = computed(() => {
  return activitySlots.value[0]?.label || "—";
});

const quarterSlotLabel = computed(() => {
  const idx = Math.floor(activitySlots.value.length * 0.25);
  return activitySlots.value[idx]?.label || "—";
});

const midSlotLabel = computed(() => {
  const idx = Math.floor(activitySlots.value.length * 0.5);
  return activitySlots.value[idx]?.label || "—";
});

const threeQuarterSlotLabel = computed(() => {
  const idx = Math.floor(activitySlots.value.length * 0.75);
  return activitySlots.value[idx]?.label || "—";
});

const lastSlotLabel = computed(() => {
  return activitySlots.value[activitySlots.value.length - 1]?.label || "现在";
});

const isCircuitActive = computed(() => {
  return (
    s.status.value?.circuit?.state === "open" ||
    s.incidents.value?.active_incident?.state === "ongoing"
  );
});

const activeIncidentId = computed(() => {
  return s.incidents.value?.active_incident?.id || null;
});

const cooldownLeft = computed(() => {
  return (
    s.status.value?.circuit?.remaining ||
    s.incidents.value?.active_incident?.remaining_seconds ||
    0
  );
});

const activeReasonLabel = computed(() => {
  const r =
    s.incidents.value?.active_incident?.reason ||
    s.status.value?.circuit?.reason ||
    "";
  return reasonLabel(r);
});

const incidentsList = computed(() => {
  return s.incidents.value?.history || [];
});

const currentIncident = computed(() => {
  return s.selectedIncident.value || null;
});

function barHeightPercent(slot) {
  if (slot.status === "circuit_open") return "100%";
  if (slot.total_count === 0) return "0%";
  const ratio = slot.total_count / maxBarVolume.value;
  const pct = Math.max(6, Math.min(100, Math.round(ratio * 100)));
  return `${pct}%`;
}

function blockedHeightPercent(slot) {
  if (slot.status === "circuit_open") return "100%";
  if (slot.total_count === 0 || slot.blocked_count === 0) return "0%";
  const ratio = slot.blocked_count / slot.total_count;
  return `${Math.max(10, Math.round(ratio * 100))}%`;
}

function errorHeightPercent(slot) {
  if (slot.status === "circuit_open") return "0%";
  if (slot.total_count === 0 || slot.failure_count === 0) return "0%";
  const ratio = slot.failure_count / slot.total_count;
  return `${Math.max(10, Math.round(ratio * 100))}%`;
}

function causeColorClass(key) {
  if (key === "banned" || key === "exceed" || key === "shielded")
    return "bg-signal-error";
  if (key === "timeout" || key === "upstream_error") return "bg-signal-warn";
  return "bg-signal-error";
}

function selectRange(range) {
  s.loadIncidents(range);
  lastUpdateTime.value = new Date().toLocaleTimeString([], { hour12: false });
}

function refreshData() {
  s.loadIncidents(currentRange.value);
  lastUpdateTime.value = new Date().toLocaleTimeString([], { hour12: false });
}

function stateLabel(state) {
  if (state === "ongoing") return t("dashboard.state_ongoing");
  if (state === "recovered") return t("dashboard.state_recovered");
  if (state === "reset") return t("dashboard.state_reset");
  return state || "—";
}

function reasonLabel(reason) {
  if (!reason) return "—";
  if (reason === "banned") return t("dashboard.reason_banned");
  if (reason === "exceed") return t("dashboard.reason_exceed");
  if (reason === "upstream_502") return t("dashboard.reason_upstream_502");
  if (reason === "upstream_503") return t("dashboard.reason_upstream_503");
  if (reason === "upstream_429") return t("dashboard.reason_upstream_429");
  if (reason === "archiver_unavailable" || reason === "upstream_403")
    return t("dashboard.reason_archiver_unavailable");
  if (reason === "timeout") return t("dashboard.reason_timeout") || "网络超时";
  return reason;
}

function formatTime(isoStr) {
  if (!isoStr) return "";
  const d = new Date(isoStr);
  if (isNaN(d.getTime())) return isoStr;
  return d.toLocaleTimeString([], { hour12: false });
}

function formatFriendlyTime(isoStr) {
  if (!isoStr) return "";
  const d = new Date(isoStr);
  if (isNaN(d.getTime())) return isoStr;

  const now = new Date();
  const isToday =
    d.getDate() === now.getDate() &&
    d.getMonth() === now.getMonth() &&
    d.getFullYear() === now.getFullYear();

  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  const isYesterday =
    d.getDate() === yesterday.getDate() &&
    d.getMonth() === yesterday.getMonth() &&
    d.getFullYear() === yesterday.getFullYear();

  const timeStr = d.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });

  if (isToday) {
    return `${t("dashboard.today") || "今天"} ${timeStr}`;
  }
  if (isYesterday) {
    return `${t("dashboard.yesterday") || "昨天"} ${timeStr}`;
  }
  const monthDay = `${d.getMonth() + 1}-${d.getDate()}`;
  return `${monthDay} ${timeStr}`;
}

function openIncident(id) {
  s.inspectIncident(id);
}

function confirmReset() {
  s.resetCircuit();
}
</script>
