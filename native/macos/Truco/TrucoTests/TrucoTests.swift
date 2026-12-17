//
//  TrucoTests.swift
//  TrucoTests
//
//  Created by Joao Vitor Guidi on 10/03/26.
//

import Testing
import Foundation
@testable import Truco

struct TrucoTests {

    @Test func snapshotBundleDecodesVersion2AndCapabilities() async throws {
        let json = """
        {
          "versions": {"core_api_version": 1, "protocol_version": 2, "snapshot_schema_version": 2},
          "mode": "offline_match",
          "locale": "en-US",
          "match": {
            "NumPlayers": 4,
            "CurrentPlayerIdx": 1,
            "MatchPoints": {"0": 4, "1": 9},
            "Players": [
              {"ID": 0, "Name": "A", "CPU": false, "Team": 0, "Hand": []},
              {"ID": 1, "Name": "B", "CPU": true, "ProvisionalCPU": true, "Team": 1, "Hand": []}
            ],
            "CurrentHand": {
              "Manilha": "7",
              "RoundCards": [
                {"PlayerID": 0, "Card": {"Rank": "", "Suit": ""}, "FaceDown": true},
                {"PlayerID": 1, "Card": {"Rank": "A", "Suit": "Espadas"}, "FaceDown": false}
              ],
              "IsMaoDeOnze": true,
              "IsMaoDeFerro": false,
              "MaoDeOnzeTeam": 1,
              "MaoDeOnzePending": true
            }
          },
          "ui": {
            "actions": {
              "local_player_id": 1,
              "local_team": 1,
              "can_play_card": true,
              "can_play_face_down": true,
              "can_ask_or_raise": false,
              "must_respond": false,
              "can_accept": false,
              "can_refuse": false,
              "can_new_hand": false,
              "can_close_session": true
            }
          }
        }
        """
        let bundle = try JSONDecoder().decode(SnapshotBundle.self, from: Data(json.utf8))
        #expect(bundle.versions?.protocol_version == 2)
        #expect(bundle.ui?.actions?.can_play_face_down == true)
        #expect(bundle.ui?.actions?.can_new_hand == false)
        let match = try #require(bundle.match)
        let scores = match.teamScores(localTeam: 1)
        #expect(scores.us == 9)
        #expect(scores.them == 4)
        #expect(match.Players?.last?.ProvisionalCPU == true)
        #expect(match.CurrentHand?.winningCardId == "1-A-Espadas-0")
    }

    @Test func appEventDecodesSeatAndInvitePayloads() async throws {
        let json = """
        {
          "kind": "failover_promoted",
          "sequence": 42,
          "timestamp": "2026-01-01T00:00:00Z",
          "payload": {"seat": 2, "host_seat": 1, "invite_key": "NEW-KEY", "code": "host_changed"}
        }
        """
        let ev = try JSONDecoder().decode(AppEvent.self, from: Data(json.utf8))
        #expect(ev.payload?.seat == 2)
        #expect(ev.payload?.host_seat == 1)
        let summary = TrucoCopy(locale: "en-US").eventSummary(ev)
        #expect(!summary.isEmpty)
    }

}
