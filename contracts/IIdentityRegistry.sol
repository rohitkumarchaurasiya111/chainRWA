// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

/**
 * @title IIdentityRegistry
 * @dev Interface for the on-chain investor identity and claim verification registry.
 */
interface IIdentityRegistry {
    struct InvestorClaim {
        uint16 country;             // ISO 3166-1 numeric country code
        bool isKYCVerified;         // KYC/AML verification status
        uint8 investorTier;         // 1: Retail, 2: Accredited, 3: Institutional
        uint64 expirationTimestamp; // Timestamp when KYC validity expires
    }

    event IdentityRegistered(address indexed investor, uint16 country, uint8 investorTier, uint64 expiration);
    event IdentityRevoked(address indexed investor);

    function registerIdentity(address investor, InvestorClaim calldata claim) external;
    function revokeIdentity(address investor) external;
    function isVerified(address investor) external view returns (bool);
    function getClaim(address investor) external view returns (InvestorClaim memory);
}
