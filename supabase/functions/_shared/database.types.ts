
export type Json = string | number | boolean | null | { [key: string]: Json | undefined } | Json[]

export type Database = {
  
  "graphql_public": {
          Tables: {
            [_ in never]: never
          }
          Views: {
            [_ in never]: never
          }
          Functions: {
            "graphql":
{ Args: { "extensions"?: Json,"operationName"?: string,"query"?: string,"variables"?: Json }; Returns: Json
                           }
          }
          Enums: {
            [_ in never]: never
          }
          CompositeTypes: {
            [_ in never]: never
          }
        },"public": {
          Tables: {
            "agents": {
                  Row: {
                    "created_at": string,"hostname": string | null,"id": string,"last_heartbeat": string | null,"name": string,"org_id": string,"revoked_at": string | null,"status": NonNullable<Json>,"token_hash": string,"token_prefix": string,"version": string | null
                  }
                  ComputedFields: never
                  Insert: {
                    "created_at"?: string,"hostname"?: string | null,"id"?: string,"last_heartbeat"?: string | null,"name": string,"org_id": string,"revoked_at"?: string | null,"status"?: NonNullable<Json>,"token_hash": string,"token_prefix"?: string,"version"?: string | null
                  }
                  Update: {
                    "created_at"?: string,"hostname"?: string | null,"id"?: string,"last_heartbeat"?: string | null,"name"?: string,"org_id"?: string,"revoked_at"?: string | null,"status"?: NonNullable<Json>,"token_hash"?: string,"token_prefix"?: string,"version"?: string | null
                  }
                  Relationships: [
                    {
      foreignKeyName: "agents_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                },"alerts": {
                  Row: {
                    "acknowledged_at": string | null,"acknowledged_by": string | null,"agent_id": string | null,"dedupe_key": string | null,"details": NonNullable<Json>,"feed_id": string | null,"id": number,"message": string,"org_id": string,"raised_at": string,"resolved_at": string | null,"severity": string,"type": string
                  }
                  ComputedFields: never
                  Insert: {
                    "acknowledged_at"?: string | null,"acknowledged_by"?: string | null,"agent_id"?: string | null,"dedupe_key"?: string | null,"details"?: NonNullable<Json>,"feed_id"?: string | null,"id"?: never,"message": string,"org_id": string,"raised_at"?: string,"resolved_at"?: string | null,"severity"?: string,"type": string
                  }
                  Update: {
                    "acknowledged_at"?: string | null,"acknowledged_by"?: string | null,"agent_id"?: string | null,"dedupe_key"?: string | null,"details"?: NonNullable<Json>,"feed_id"?: string | null,"id"?: never,"message"?: string,"org_id"?: string,"raised_at"?: string,"resolved_at"?: string | null,"severity"?: string,"type"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "alerts_agent_id_fkey"
      columns: ["agent_id"]
isOneToOne: false
      referencedRelation: "agents"
      referencedColumns: ["id"]
    },{
      foreignKeyName: "alerts_feed_id_fkey"
      columns: ["feed_id"]
isOneToOne: false
      referencedRelation: "feeds"
      referencedColumns: ["id"]
    },{
      foreignKeyName: "alerts_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                },"audit_log": {
                  Row: {
                    "action": string,"actor_id": string | null,"at": string,"id": number,"new_row": Json | null,"old_row": Json | null,"org_id": string,"row_id": string | null,"table_name": string
                  }
                  ComputedFields: never
                  Insert: {
                    "action": string,"actor_id"?: string | null,"at"?: string,"id"?: never,"new_row"?: Json | null,"old_row"?: Json | null,"org_id": string,"row_id"?: string | null,"table_name": string
                  }
                  Update: {
                    "action"?: string,"actor_id"?: string | null,"at"?: string,"id"?: never,"new_row"?: Json | null,"old_row"?: Json | null,"org_id"?: string,"row_id"?: string | null,"table_name"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "audit_log_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                },"breaks": {
                  Row: {
                    "actual_seconds": number | null,"auto_return": boolean,"break_uid": string,"created_at": string,"end_at": string | null,"end_pts": number | null,"end_reason": string | null,"event_id": number,"feed_id": string,"id": number,"kind": string,"org_id": string,"planned_seconds": number | null,"repeats": number,"segmentation_type_id": number | null,"segmentation_type_name": string | null,"start_at": string,"start_pts": number | null,"status": string,"updated_at": string
                  }
                  ComputedFields: never
                  Insert: {
                    "actual_seconds"?: number | null,"auto_return"?: boolean,"break_uid": string,"created_at"?: string,"end_at"?: string | null,"end_pts"?: number | null,"end_reason"?: string | null,"event_id": number,"feed_id": string,"id"?: never,"kind": string,"org_id": string,"planned_seconds"?: number | null,"repeats"?: number,"segmentation_type_id"?: number | null,"segmentation_type_name"?: string | null,"start_at": string,"start_pts"?: number | null,"status"?: string,"updated_at"?: string
                  }
                  Update: {
                    "actual_seconds"?: number | null,"auto_return"?: boolean,"break_uid"?: string,"created_at"?: string,"end_at"?: string | null,"end_pts"?: number | null,"end_reason"?: string | null,"event_id"?: number,"feed_id"?: string,"id"?: never,"kind"?: string,"org_id"?: string,"planned_seconds"?: number | null,"repeats"?: number,"segmentation_type_id"?: number | null,"segmentation_type_name"?: string | null,"start_at"?: string,"start_pts"?: number | null,"status"?: string,"updated_at"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "breaks_feed_id_org_id_fkey"
      columns: ["feed_id","org_id"]
isOneToOne: false
      referencedRelation: "feeds"
      referencedColumns: ["id","org_id"]
    }
                  ]
                },"cue_events": {
                  Row: {
                    "agent_id": string | null,"command": string,"command_type": number,"crc_ok": boolean,"created_at": string,"decoded": NonNullable<Json>,"error": string | null,"event_id": number | null,"event_uid": string,"feed_id": string,"id": number,"is_out": boolean,"org_id": string,"output_actions": NonNullable<Json>,"pid": number | null,"pts_adjustment": number,"raw_hex": string,"received_at": string,"segmentation_type_id": number | null,"splice_time": string | null,"splice_time_pts": number | null,"summary": string
                  }
                  ComputedFields: never
                  Insert: {
                    "agent_id"?: string | null,"command": string,"command_type": number,"crc_ok": boolean,"created_at"?: string,"decoded": NonNullable<Json>,"error"?: string | null,"event_id"?: number | null,"event_uid": string,"feed_id": string,"id"?: never,"is_out"?: boolean,"org_id": string,"output_actions"?: NonNullable<Json>,"pid"?: number | null,"pts_adjustment"?: number,"raw_hex": string,"received_at": string,"segmentation_type_id"?: number | null,"splice_time"?: string | null,"splice_time_pts"?: number | null,"summary"?: string
                  }
                  Update: {
                    "agent_id"?: string | null,"command"?: string,"command_type"?: number,"crc_ok"?: boolean,"created_at"?: string,"decoded"?: NonNullable<Json>,"error"?: string | null,"event_id"?: number | null,"event_uid"?: string,"feed_id"?: string,"id"?: never,"is_out"?: boolean,"org_id"?: string,"output_actions"?: NonNullable<Json>,"pid"?: number | null,"pts_adjustment"?: number,"raw_hex"?: string,"received_at"?: string,"segmentation_type_id"?: number | null,"splice_time"?: string | null,"splice_time_pts"?: number | null,"summary"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "cue_events_agent_id_fkey"
      columns: ["agent_id"]
isOneToOne: false
      referencedRelation: "agents"
      referencedColumns: ["id"]
    },{
      foreignKeyName: "cue_events_feed_id_org_id_fkey"
      columns: ["feed_id","org_id"]
isOneToOne: false
      referencedRelation: "feeds"
      referencedColumns: ["id","org_id"]
    }
                  ]
                },"feed_stats_minutely": {
                  Row: {
                    "bytes_in": number,"created_at": string,"cues": number,"feed_id": string,"input_connected": boolean,"input_mbps": number,"input_reconnects": number,"minute": string,"monitor_dropped": number,"org_id": string,"packets_in": number,"receivers": number
                  }
                  ComputedFields: never
                  Insert: {
                    "bytes_in"?: number,"created_at"?: string,"cues"?: number,"feed_id": string,"input_connected": boolean,"input_mbps"?: number,"input_reconnects"?: number,"minute": string,"monitor_dropped"?: number,"org_id": string,"packets_in"?: number,"receivers"?: number
                  }
                  Update: {
                    "bytes_in"?: number,"created_at"?: string,"cues"?: number,"feed_id"?: string,"input_connected"?: boolean,"input_mbps"?: number,"input_reconnects"?: number,"minute"?: string,"monitor_dropped"?: number,"org_id"?: string,"packets_in"?: number,"receivers"?: number
                  }
                  Relationships: [
                    {
      foreignKeyName: "feed_stats_minutely_feed_id_org_id_fkey"
      columns: ["feed_id","org_id"]
isOneToOne: false
      referencedRelation: "feeds"
      referencedColumns: ["id","org_id"]
    }
                  ]
                },"feeds": {
                  Row: {
                    "agent_id": string | null,"created_at": string,"enabled": boolean,"id": string,"input_address": string,"input_latency_ms": number,"input_mode": Database["public"]['Enums']["input_mode"],"input_passphrase": string | null,"input_passphrase_set": boolean | null,"input_stream_id": string,"name": string,"org_id": string,"read_timeout_ms": number,"updated_at": string
                  }
                  ComputedFields: never
                  Insert: {
                    "agent_id"?: string | null,"created_at"?: string,"enabled"?: boolean,"id"?: string,"input_address": string,"input_latency_ms"?: number,"input_mode"?: Database["public"]['Enums']["input_mode"],"input_passphrase"?: string | null,"input_passphrase_set"?: never,"input_stream_id"?: string,"name": string,"org_id": string,"read_timeout_ms"?: number,"updated_at"?: string
                  }
                  Update: {
                    "agent_id"?: string | null,"created_at"?: string,"enabled"?: boolean,"id"?: string,"input_address"?: string,"input_latency_ms"?: number,"input_mode"?: Database["public"]['Enums']["input_mode"],"input_passphrase"?: string | null,"input_passphrase_set"?: never,"input_stream_id"?: string,"name"?: string,"org_id"?: string,"read_timeout_ms"?: number,"updated_at"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "feeds_agent_id_org_id_fkey"
      columns: ["agent_id","org_id"]
isOneToOne: false
      referencedRelation: "agents"
      referencedColumns: ["id","org_id"]
    },{
      foreignKeyName: "feeds_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                },"members": {
                  Row: {
                    "created_at": string,"org_id": string,"role": Database["public"]['Enums']["member_role"],"user_id": string
                  }
                  ComputedFields: never
                  Insert: {
                    "created_at"?: string,"org_id": string,"role"?: Database["public"]['Enums']["member_role"],"user_id": string
                  }
                  Update: {
                    "created_at"?: string,"org_id"?: string,"role"?: Database["public"]['Enums']["member_role"],"user_id"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "members_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                },"organizations": {
                  Row: {
                    "created_at": string,"id": string,"name": string
                  }
                  ComputedFields: never
                  Insert: {
                    "created_at"?: string,"id"?: string,"name": string
                  }
                  Update: {
                    "created_at"?: string,"id"?: string,"name"?: string
                  }
                  Relationships: [
                    
                  ]
                },"outputs": {
                  Row: {
                    "address": string,"created_at": string,"enabled": boolean,"feed_id": string,"id": string,"latency_ms": number,"max_receivers": number,"name": string,"org_id": string,"passphrase": string | null,"passphrase_set": boolean | null,"rule_set_id": string | null,"safe_mode": Database["public"]['Enums']["safe_mode"],"updated_at": string
                  }
                  ComputedFields: never
                  Insert: {
                    "address": string,"created_at"?: string,"enabled"?: boolean,"feed_id": string,"id"?: string,"latency_ms"?: number,"max_receivers"?: number,"name": string,"org_id": string,"passphrase"?: string | null,"passphrase_set"?: never,"rule_set_id"?: string | null,"safe_mode"?: Database["public"]['Enums']["safe_mode"],"updated_at"?: string
                  }
                  Update: {
                    "address"?: string,"created_at"?: string,"enabled"?: boolean,"feed_id"?: string,"id"?: string,"latency_ms"?: number,"max_receivers"?: number,"name"?: string,"org_id"?: string,"passphrase"?: string | null,"passphrase_set"?: never,"rule_set_id"?: string | null,"safe_mode"?: Database["public"]['Enums']["safe_mode"],"updated_at"?: string
                  }
                  Relationships: [
                    {
      foreignKeyName: "outputs_feed_id_org_id_fkey"
      columns: ["feed_id","org_id"]
isOneToOne: false
      referencedRelation: "feeds"
      referencedColumns: ["id","org_id"]
    },{
      foreignKeyName: "outputs_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    },{
      foreignKeyName: "outputs_rule_set_id_org_id_fkey"
      columns: ["rule_set_id","org_id"]
isOneToOne: false
      referencedRelation: "rule_sets"
      referencedColumns: ["id","org_id"]
    }
                  ]
                },"rule_sets": {
                  Row: {
                    "created_at": string,"id": string,"name": string,"org_id": string,"rules": NonNullable<Json>,"updated_at": string,"version": number
                  }
                  ComputedFields: never
                  Insert: {
                    "created_at"?: string,"id"?: string,"name": string,"org_id": string,"rules"?: NonNullable<Json>,"updated_at"?: string,"version"?: number
                  }
                  Update: {
                    "created_at"?: string,"id"?: string,"name"?: string,"org_id"?: string,"rules"?: NonNullable<Json>,"updated_at"?: string,"version"?: number
                  }
                  Relationships: [
                    {
      foreignKeyName: "rule_sets_org_id_fkey"
      columns: ["org_id"]
isOneToOne: false
      referencedRelation: "organizations"
      referencedColumns: ["id"]
    }
                  ]
                }
          }
          Views: {
            [_ in never]: never
          }
          Functions: {
            "agent_ingest_events":
{ Args: { "p_agent_id": string,"p_events": Json }; Returns: Json
                           },
"audit_redact":
{ Args: { "r": Json }; Returns: Json
                           },
"create_organization":
{ Args: { "p_name": string }; Returns: string
                           },
"feed_overview":
{ Args: Record<PropertyKey, never>; Returns: {
              "agent_id": string,"agent_last_heartbeat": string,"agent_name": string,"agent_status": Json,"cues_last_hour": number,"enabled": boolean,"feed_id": string,"last_cue_at": string,"last_cue_summary": string,"name": string,"org_id": string
            }[]
                           },
"has_org_role":
{ Args: { "p_min"?: Database["public"]['Enums']["member_role"],"p_org": string }; Returns: boolean
                           },
"role_rank":
{ Args: { "r": Database["public"]['Enums']["member_role"] }; Returns: number
                           }
          }
          Enums: {
            "input_mode": "caller"|"listener","member_role": "viewer"|"operator"|"admin","safe_mode": "pass"|"strip"
          }
          CompositeTypes: {
            [_ in never]: never
          }
        }
}

type DatabaseWithoutInternals = Omit<Database, '__InternalSupabase'>

type DefaultSchema = DatabaseWithoutInternals[Extract<keyof Database, "public">]

export type Tables<
  DefaultSchemaTableNameOrOptions extends
    | keyof (DefaultSchema["Tables"] & DefaultSchema["Views"])
    | { schema: keyof DatabaseWithoutInternals },
  TableName extends DefaultSchemaTableNameOrOptions extends {
    schema: keyof DatabaseWithoutInternals
  }
    ? keyof (DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"] &
        DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Views"])
    : never = never
> = DefaultSchemaTableNameOrOptions extends { schema: keyof DatabaseWithoutInternals }
  ? (DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"] &
      DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Views"])[TableName] extends {
      Row: infer R
    }
    ? R
    : never
  : DefaultSchemaTableNameOrOptions extends keyof (DefaultSchema["Tables"] & DefaultSchema["Views"])
  ? (DefaultSchema["Tables"] & DefaultSchema["Views"])[DefaultSchemaTableNameOrOptions] extends {
      Row: infer R
    }
    ? R
    : never
  : never

export type TablesInsert<
  DefaultSchemaTableNameOrOptions extends
    | keyof DefaultSchema["Tables"]
    | { schema: keyof DatabaseWithoutInternals },
  TableName extends DefaultSchemaTableNameOrOptions extends {
    schema: keyof DatabaseWithoutInternals
  }
    ? keyof DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"]
    : never = never
> = DefaultSchemaTableNameOrOptions extends { schema: keyof DatabaseWithoutInternals }
  ? DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"][TableName] extends {
      Insert: infer I
    }
    ? I
    : never
  : DefaultSchemaTableNameOrOptions extends keyof DefaultSchema["Tables"]
  ? DefaultSchema["Tables"][DefaultSchemaTableNameOrOptions] extends {
      Insert: infer I
    }
    ? I
    : never
  : never

export type TablesUpdate<
  DefaultSchemaTableNameOrOptions extends
    | keyof DefaultSchema["Tables"]
    | { schema: keyof DatabaseWithoutInternals },
  TableName extends DefaultSchemaTableNameOrOptions extends {
    schema: keyof DatabaseWithoutInternals
  }
    ? keyof DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"]
    : never = never
> = DefaultSchemaTableNameOrOptions extends { schema: keyof DatabaseWithoutInternals }
  ? DatabaseWithoutInternals[DefaultSchemaTableNameOrOptions["schema"]]["Tables"][TableName] extends {
      Update: infer U
    }
    ? U
    : never
  : DefaultSchemaTableNameOrOptions extends keyof DefaultSchema["Tables"]
  ? DefaultSchema["Tables"][DefaultSchemaTableNameOrOptions] extends {
      Update: infer U
    }
    ? U
    : never
  : never

export type Enums<
  DefaultSchemaEnumNameOrOptions extends
    | keyof DefaultSchema["Enums"]
    | { schema: keyof DatabaseWithoutInternals },
  EnumName extends DefaultSchemaEnumNameOrOptions extends {
    schema: keyof DatabaseWithoutInternals
  }
    ? keyof DatabaseWithoutInternals[DefaultSchemaEnumNameOrOptions["schema"]]["Enums"]
    : never = never
> = DefaultSchemaEnumNameOrOptions extends { schema: keyof DatabaseWithoutInternals }
  ? DatabaseWithoutInternals[DefaultSchemaEnumNameOrOptions["schema"]]["Enums"][EnumName]
  : DefaultSchemaEnumNameOrOptions extends keyof DefaultSchema["Enums"]
  ? DefaultSchema["Enums"][DefaultSchemaEnumNameOrOptions]
  : never

export type CompositeTypes<
  PublicCompositeTypeNameOrOptions extends
    | keyof DefaultSchema["CompositeTypes"]
    | { schema: keyof DatabaseWithoutInternals },
  CompositeTypeName extends PublicCompositeTypeNameOrOptions extends {
    schema: keyof DatabaseWithoutInternals
  }
    ? keyof DatabaseWithoutInternals[PublicCompositeTypeNameOrOptions["schema"]]["CompositeTypes"]
    : never = never
> = PublicCompositeTypeNameOrOptions extends { schema: keyof DatabaseWithoutInternals }
  ? DatabaseWithoutInternals[PublicCompositeTypeNameOrOptions["schema"]]["CompositeTypes"][CompositeTypeName]
  : PublicCompositeTypeNameOrOptions extends keyof DefaultSchema["CompositeTypes"]
  ? DefaultSchema["CompositeTypes"][PublicCompositeTypeNameOrOptions]
  : never

export const Constants = {
  "graphql_public": {
          Enums: {
            
          }
        },"public": {
          Enums: {
            "input_mode": ["caller", "listener"],"member_role": ["viewer", "operator", "admin"],"safe_mode": ["pass", "strip"]
          }
        }
} as const
