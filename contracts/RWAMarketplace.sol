// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import "./RWAToken.sol";
import "./IComplianceModule.sol";
import "./IIdentityRegistry.sol";

/**
 * @title RWAMarketplace
 * @dev Compliant Secondary Trading & Escrow Marketplace with Dynamic Guardrail Pricing (Circuit Breakers).
 * Enforces dynamic fair value pricing corridors (floor -10%, ceiling +5%) based on par value and accrued interest.
 */
contract RWAMarketplace {
    address public admin;
    address payable public treasury;
    uint256 public protocolFeeBps; // e.g. 50 = 0.5% (basis points)

    struct AssetParams {
        uint256 parValue;          // Face Value per whole token in wei (or base currency units)
        uint256 yieldBps;          // Annual Yield in Basis Points (e.g. 1800 = 18%)
        uint256 issuanceTimestamp; // Unix timestamp of issuance / starting interest accumulation
        string legalDocHash;       // IPFS/SHA-256 hash of legal prospectus / indenture
        bool isRegistered;         // Registration flag
    }

    struct Listing {
        uint256 id;
        address token;
        address payable seller;
        uint256 amount;            // Token amount (in standard token base units, e.g. 10 * 10^18 for 10 tokens)
        uint256 pricePerToken;     // Price per whole token in wei (e.g. 102 * 10^18)
        bool active;
        uint256 createdAt;
    }

    // Mapping from token address to asset valuation parameters
    mapping(address => AssetParams) public assetParams;

    // Listing storage
    uint256 public nextListingId;
    mapping(uint256 => Listing) public listings;

    event AssetRegistered(
        address indexed token,
        uint256 parValue,
        uint256 yieldBps,
        uint256 issuanceTimestamp,
        string legalDocHash
    );

    event AssetListed(
        uint256 indexed listingId,
        address indexed token,
        address indexed seller,
        uint256 amount,
        uint256 pricePerToken,
        uint256 fairValue,
        uint256 floorPrice,
        uint256 ceilingPrice
    );

    event AssetPurchased(
        uint256 indexed listingId,
        address indexed token,
        address indexed buyer,
        address seller,
        uint256 amount,
        uint256 totalPrice,
        uint256 protocolFee
    );

    event ListingCancelled(uint256 indexed listingId, address indexed seller, uint256 amount);
    event ProtocolFeeUpdated(uint256 newFeeBps);
    event TreasuryUpdated(address newTreasury);

    modifier onlyAdmin() {
        require(msg.sender == admin, "Marketplace: Caller Not Authorized Admin");
        _;
    }

    constructor(address payable _treasury, uint256 _protocolFeeBps) {
        require(_treasury != address(0), "Marketplace: Zero Treasury Address");
        admin = msg.sender;
        treasury = _treasury;
        protocolFeeBps = _protocolFeeBps;
    }

    function setProtocolFeeBps(uint256 _feeBps) external onlyAdmin {
        require(_feeBps <= 1000, "Marketplace: Fee Cannot Exceed 10%");
        protocolFeeBps = _feeBps;
        emit ProtocolFeeUpdated(_feeBps);
    }

    function setTreasury(address payable _treasury) external onlyAdmin {
        require(_treasury != address(0), "Marketplace: Zero Treasury Address");
        treasury = _treasury;
        emit TreasuryUpdated(_treasury);
    }

    /**
     * @notice Registers regulatory asset parameters for an RWA token.
     */
    function registerAsset(
        address token,
        uint256 parValue,
        uint256 yieldBps,
        string calldata legalDocHash
    ) external onlyAdmin {
        require(token != address(0), "Marketplace: Zero Token Address");
        require(parValue > 0, "Marketplace: Par Value Must Be Positive");

        assetParams[token] = AssetParams({
            parValue: parValue,
            yieldBps: yieldBps,
            issuanceTimestamp: block.timestamp,
            legalDocHash: legalDocHash,
            isRegistered: true
        });

        emit AssetRegistered(token, parValue, yieldBps, block.timestamp, legalDocHash);
    }

    /**
     * @notice Calculates the dynamic Fair Value (Dirty Price) of an asset token.
     * Fair Value = Par Value + Accrued Interest
     * Accrued Interest = Par Value * (Yield Bps / 10000) * (Elapsed Seconds / (365 * 86400))
     */
    function getFairValue(address token) public view returns (uint256) {
        AssetParams memory params = assetParams[token];
        require(params.isRegistered, "Marketplace: Asset Not Registered");

        if (block.timestamp <= params.issuanceTimestamp || params.yieldBps == 0) {
            return params.parValue;
        }

        uint256 elapsed = block.timestamp - params.issuanceTimestamp;
        // Accrued interest = (ParValue * yieldBps * elapsed) / (10000 * 365 days)
        uint256 accruedInterest = (params.parValue * params.yieldBps * elapsed) / (10000 * 365 days);
        return params.parValue + accruedInterest;
    }

    /**
     * @notice Computes allowable price corridor: [Floor (-10%), Ceiling (+5%)] of current Fair Value.
     */
    function getPriceCorridor(address token) public view returns (uint256 floorLimit, uint256 ceilingLimit, uint256 fairValue) {
        fairValue = getFairValue(token);
        // Floor limit = Fair Value * 90 / 100 (-10%)
        floorLimit = (fairValue * 90) / 100;
        // Ceiling limit = Fair Value * 105 / 100 (+5%)
        ceilingLimit = (fairValue * 105) / 100;
    }

    /**
     * @notice Lists asset tokens for secondary sale within regulatory guardrails.
     * Seller must have approved this contract for at least `amount` tokens.
     */
    function listAsset(address token, uint256 amount, uint256 pricePerToken) external returns (uint256) {
        require(amount > 0, "Marketplace: Amount Must Be Greater Than Zero");
        AssetParams memory params = assetParams[token];
        require(params.isRegistered, "Marketplace: Asset Not Registered");

        (uint256 floorLimit, uint256 ceilingLimit, uint256 fairValue) = getPriceCorridor(token);
        require(
            pricePerToken >= floorLimit && pricePerToken <= ceilingLimit,
            "Marketplace: Price out of regulatory corridor"
        );

        // Escrow the seller's RWAToken into this contract
        // Reverts if seller has not approved or if sender/recipient is frozen/un-whitelisted
        bool transferred = RWAToken(token).transferFrom(msg.sender, address(this), amount);
        require(transferred, "Marketplace: Escrow Transfer Failed");

        uint256 listingId = nextListingId++;
        listings[listingId] = Listing({
            id: listingId,
            token: token,
            seller: payable(msg.sender),
            amount: amount,
            pricePerToken: pricePerToken,
            active: true,
            createdAt: block.timestamp
        });

        emit AssetListed(
            listingId,
            token,
            msg.sender,
            amount,
            pricePerToken,
            fairValue,
            floorLimit,
            ceilingLimit
        );

        return listingId;
    }

    /**
     * @notice Buys an active listing.
     * msg.value must cover (amount * pricePerToken / tokenUnit) + protocol fee.
     * Transports tokens from escrow to buyer (enforcing ERC-3643 KYC compliance via RWAToken).
     */
    function buyAsset(uint256 listingId) external payable {
        Listing storage listing = listings[listingId];
        require(listing.active, "Marketplace: Listing Not Active");

        uint8 dec = RWAToken(listing.token).decimals();
        uint256 unit = 10 ** dec;

        // Gross total in wei: (amount of tokens * pricePerWholeToken) / (10^decimals)
        // If decimals is 0, unit is 1.
        uint256 grossTotal = (listing.amount * listing.pricePerToken) / unit;
        uint256 fee = (grossTotal * protocolFeeBps) / 10000;
        uint256 requiredPayment = grossTotal + fee;

        require(msg.value >= requiredPayment, "Marketplace: Insufficient Payment Sent");

        listing.active = false;

        // Collect protocol fee to treasury
        if (fee > 0) {
            (bool feeSent, ) = treasury.call{value: fee}("");
            require(feeSent, "Marketplace: Treasury Fee Transfer Failed");
        }

        // Forward net proceeds to seller
        (bool sellerPaid, ) = listing.seller.call{value: grossTotal}("");
        require(sellerPaid, "Marketplace: Seller Proceeds Transfer Failed");

        // Refund any excess payment to buyer
        uint256 excess = msg.value - requiredPayment;
        if (excess > 0) {
            (bool refunded, ) = payable(msg.sender).call{value: excess}("");
            require(refunded, "Marketplace: Refund Failed");
        }

        // Transfer escrowed tokens to buyer. Underlying RWAToken checks ERC-3643 compliance for msg.sender!
        bool tokenDelivered = RWAToken(listing.token).transfer(msg.sender, listing.amount);
        require(tokenDelivered, "Marketplace: Token Delivery Failed");

        emit AssetPurchased(
            listingId,
            listing.token,
            msg.sender,
            listing.seller,
            listing.amount,
            grossTotal,
            fee
        );
    }

    /**
     * @notice Cancels an active listing and returns escrowed tokens to the seller.
     */
    function cancelListing(uint256 listingId) external {
        Listing storage listing = listings[listingId];
        require(listing.active, "Marketplace: Listing Not Active");
        require(listing.seller == msg.sender || msg.sender == admin, "Marketplace: Caller Not Seller Or Admin");

        listing.active = false;

        bool returned = RWAToken(listing.token).transfer(listing.seller, listing.amount);
        require(returned, "Marketplace: Token Refund Transfer Failed");

        emit ListingCancelled(listingId, listing.seller, listing.amount);
    }

    /**
     * @notice Returns all active listings.
     */
    function getActiveListings() external view returns (Listing[] memory) {
        uint256 activeCount = 0;
        for (uint256 i = 0; i < nextListingId; i++) {
            if (listings[i].active) {
                activeCount++;
            }
        }

        Listing[] memory activeListings = new Listing[](activeCount);
        uint256 idx = 0;
        for (uint256 i = 0; i < nextListingId; i++) {
            if (listings[i].active) {
                activeListings[idx] = listings[i];
                idx++;
            }
        }

        return activeListings;
    }
}
